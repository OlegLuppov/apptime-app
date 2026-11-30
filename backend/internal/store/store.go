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
	ID              int64     `gorm:"primaryKey" json:"id"`
	UserID          int64     `json:"-"`
	URL             string    `json:"url"`
	IntervalSeconds int       `json:"interval_seconds"`
	CreatedAt       time.Time `json:"created_at"`
}

func (s *Store) CreateMonitor(ctx context.Context, monitor *Monitor) error {
	return s.db.WithContext(ctx).Create(monitor).Error
}

func (s *Store) ListMonitors(ctx context.Context, userID int64) ([]Monitor, error) {
	monitors := []Monitor{}
	err := s.db.WithContext(ctx).Where("user_id = ?", userID).Order("id DESC").Find(&monitors).Error
	return monitors, err
}

type Store struct{ db *gorm.DB }

func New(db *gorm.DB) *Store { return &Store{db: db} }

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

func (s *Store) FindUserByEmail(ctx context.Context, email string) (User, error) {
	var user User
	err := s.db.WithContext(ctx).Where("email = ?", email).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return user, ErrNotFound
	}
	return user, err
}

func (s *Store) FindUserByID(ctx context.Context, id int64) (User, error) {
	var user User
	err := s.db.WithContext(ctx).First(&user, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return user, ErrNotFound
	}
	return user, err
}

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

func (s *Store) DeleteSession(ctx context.Context, hash string) error {
	return s.db.WithContext(ctx).Where("token_hash = ?", hash).Delete(&RefreshSession{}).Error
}

func (s *Store) CreateSession(ctx context.Context, session *RefreshSession) error {
	return s.db.WithContext(ctx).Create(session).Error
}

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
