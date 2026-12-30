package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrDuplicateEmail = errors.New("email already registered")
var ErrNotFound = errors.New("not found")
var ErrMonitorQuota = errors.New("monitor quota reached")
var ErrMonitorRate = errors.New("monitor creation rate exceeded")

const MonitorQuota = 100
const MonitorPageSize = 25
const MonitorRatePerMinute = 10
const MonitorRequestsPerMinute = 120

type User struct {
	ID           int64 `gorm:"primaryKey"`
	Email        string
	Name         string
	AvatarURL    string
	PasswordHash string
	CreatedAt    time.Time
}

type RefreshSession struct {
	ID        int64 `gorm:"primaryKey"`
	UserID    int64
	TokenHash string
	ExpiresAt time.Time
	CreatedAt time.Time
}

type Monitor struct {
	ID              int64      `gorm:"primaryKey" json:"id"`
	UserID          int64      `json:"-"`
	URL             string     `json:"url"`
	IntervalSeconds int        `json:"interval_seconds"`
	CreatedAt       time.Time  `json:"created_at"`
	Version         int64      `json:"version" gorm:"default:1"`
	NextCheckAt     time.Time  `json:"next_check_at" gorm:"default:CURRENT_TIMESTAMP"`
	LeaseToken      *string    `json:"-"`
	LeaseUntil      *time.Time `json:"-"`
	Status          string     `json:"status" gorm:"default:unknown"`
	LastCheckedAt   *time.Time `json:"last_checked_at"`
	LastHTTPCode    *int       `json:"last_http_code"`
	LastError       *string    `json:"last_error"`
}

// AllowMonitorRequest atomically limits all monitor requests across server instances.
func (s *Store) AllowMonitorRequest(ctx context.Context, userID int64) (bool, error) {
	var allowedID int64
	result := s.db.WithContext(ctx).Raw(`
		INSERT INTO monitor_request_limits (user_id, window_start, request_count)
		VALUES (?, clock_timestamp(), 1)
		ON CONFLICT (user_id) DO UPDATE SET
			window_start = CASE WHEN monitor_request_limits.window_start <= clock_timestamp() - interval '1 minute' THEN clock_timestamp() ELSE monitor_request_limits.window_start END,
			request_count = CASE WHEN monitor_request_limits.window_start <= clock_timestamp() - interval '1 minute' THEN 1 ELSE monitor_request_limits.request_count + 1 END
		WHERE monitor_request_limits.window_start <= clock_timestamp() - interval '1 minute' OR monitor_request_limits.request_count < ?
		RETURNING user_id`, userID, MonitorRequestsPerMinute).Scan(&allowedID)
	return result.RowsAffected > 0, result.Error
}

// CreateMonitor enforces the owner's quota and creation rate in a transaction.
func (s *Store) CreateMonitor(ctx context.Context, monitor *Monitor) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Lock the owner before counting so concurrent requests cannot exceed either limit.
		var owner User
		if err := tx.Select("id").Clauses(clause.Locking{Strength: "UPDATE"}).First(&owner, monitor.UserID).Error; err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&Monitor{}).Where("user_id = ?", monitor.UserID).Count(&count).Error; err != nil {
			return err
		}
		if count >= MonitorQuota {
			return ErrMonitorQuota
		}
		if err := tx.Exec(`DELETE FROM monitor_creations WHERE user_id = ? AND created_at <= clock_timestamp() - interval '1 minute'`, monitor.UserID).Error; err != nil {
			return err
		}
		if err := tx.Table("monitor_creations").Where("user_id = ?", monitor.UserID).Count(&count).Error; err != nil {
			return err
		}
		if count >= MonitorRatePerMinute {
			return ErrMonitorRate
		}
		if err := tx.Raw(`SELECT clock_timestamp()`).Scan(&monitor.CreatedAt).Error; err != nil {
			return err
		}
		if err := tx.Create(monitor).Error; err != nil {
			return err
		}
		return tx.Exec(`INSERT INTO monitor_creations (monitor_id, user_id, created_at) VALUES (?, ?, ?)`, monitor.ID, monitor.UserID, monitor.CreatedAt).Error
	})
}

// UpdateMonitor updates an owned monitor and returns its persisted values.
func (s *Store) UpdateMonitor(ctx context.Context, userID, id int64, url string, interval int) (Monitor, error) {
	var monitor Monitor
	result := s.db.WithContext(ctx).Model(&monitor).
		Clauses(clause.Returning{}).
		Where("id = ? AND user_id = ?", id, userID).
		Updates(map[string]any{
			"url": url, "interval_seconds": interval, "version": gorm.Expr("version + 1"),
			"next_check_at": gorm.Expr("clock_timestamp()"), "lease_token": nil, "lease_until": nil,
			"status": "unknown", "last_checked_at": nil, "last_http_code": nil, "last_error": nil,
		})
	if result.Error != nil {
		return Monitor{}, result.Error
	}
	if result.RowsAffected == 0 {
		return Monitor{}, ErrNotFound
	}
	return monitor, nil
}

// DeleteMonitor removes an owned monitor.
func (s *Store) DeleteMonitor(ctx context.Context, userID, id int64) error {
	result := s.db.WithContext(ctx).Where("id = ? AND user_id = ?", id, userID).Delete(&Monitor{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// ListMonitors returns a page in descending ID order; a positive before excludes that ID.
func (s *Store) ListMonitors(ctx context.Context, userID, before int64) ([]Monitor, error) {
	monitors := []Monitor{}
	query := s.db.WithContext(ctx).Where("user_id = ?", userID)
	if before > 0 {
		query = query.Where("id < ?", before)
	}
	err := query.Order("id DESC").Limit(MonitorPageSize).Find(&monitors).Error
	return monitors, err
}

type Store struct{ db *gorm.DB }

// New creates a store backed by the given database.
func New(db *gorm.DB) *Store { return &Store{db: db} }

// Register atomically persists a user and their initial refresh session.
func (s *Store) Register(ctx context.Context, user *User, session *RefreshSession) error {
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(user).Error; err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "users_email_key" {
				return ErrDuplicateEmail
			}
			return err
		}
		session.UserID = user.ID
		return tx.Create(session).Error
	})
	return err
}

// FindUserByEmail returns ErrNotFound when no account has the given email.
func (s *Store) FindUserByEmail(ctx context.Context, email string) (User, error) {
	var user User
	err := s.db.WithContext(ctx).Where("email = ?", email).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return user, ErrNotFound
	}
	return user, err
}

// FindUserByID returns ErrNotFound when the account does not exist.
func (s *Store) FindUserByID(ctx context.Context, id int64) (User, error) {
	var user User
	err := s.db.WithContext(ctx).First(&user, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return user, ErrNotFound
	}
	return user, err
}

// UpdateUserName returns the updated user or ErrNotFound.
func (s *Store) UpdateUserName(ctx context.Context, id int64, name string) (User, error) {
	var user User
	result := s.db.WithContext(ctx).Model(&user).Clauses(clause.Returning{}).Where("id = ?", id).Update("name", name)
	if result.Error != nil {
		return User{}, result.Error
	}
	if result.RowsAffected == 0 {
		return User{}, ErrNotFound
	}
	return user, nil
}

// UpdateUserProfile saves the name and avatar URL, returning the updated user.
func (s *Store) UpdateUserProfile(ctx context.Context, id int64, name, avatarURL string) (User, error) {
	var user User
	result := s.db.WithContext(ctx).Model(&user).Clauses(clause.Returning{}).Where("id = ?", id).Updates(map[string]any{"name": name, "avatar_url": avatarURL})
	if result.Error != nil {
		return User{}, result.Error
	}
	if result.RowsAffected == 0 {
		return User{}, ErrNotFound
	}
	return user, nil
}

// DeleteSession revokes the session identified by its token hash.
func (s *Store) DeleteSession(ctx context.Context, hash string) error {
	return s.db.WithContext(ctx).Where("token_hash = ?", hash).Delete(&RefreshSession{}).Error
}

// CreateSession persists a refresh session.
func (s *Store) CreateSession(ctx context.Context, session *RefreshSession) error {
	return s.db.WithContext(ctx).Create(session).Error
}

// RotateSession atomically replaces an unexpired session and returns its user ID.
func (s *Store) RotateSession(ctx context.Context, oldHash string, now time.Time, newSession *RefreshSession) (int64, error) {
	var userID int64
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var consumed struct{ UserID int64 }
		result := tx.Raw("DELETE FROM refresh_sessions WHERE token_hash = ? AND expires_at > ? RETURNING user_id", oldHash, now).Scan(&consumed)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrNotFound
		}
		userID = consumed.UserID
		newSession.UserID = userID
		return tx.Create(newSession).Error
	})
	return userID, err
}
