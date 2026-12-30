package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"time"

	"gorm.io/gorm"
)

// CheckResult contains only the outcome, never response bodies or target credentials.
type CheckResult struct {
	CheckedAt time.Time
	HTTPCode  *int
	Error     *string
}

// ClaimMonitor leases the earliest due monitor without blocking other workers.
func (s *Store) ClaimMonitor(ctx context.Context) (Monitor, bool, error) {
	var bytes [16]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return Monitor{}, false, err
	}
	var monitor Monitor
	result := s.db.WithContext(ctx).Raw(`
		WITH due AS (
			SELECT id FROM monitors
			WHERE next_check_at <= clock_timestamp()
			AND (lease_until IS NULL OR lease_until <= clock_timestamp())
			ORDER BY next_check_at, id FOR UPDATE SKIP LOCKED LIMIT 1
		)
		UPDATE monitors SET lease_token = ?, lease_until = clock_timestamp() + interval '30 seconds'
		FROM due WHERE monitors.id = due.id RETURNING monitors.*`, hex.EncodeToString(bytes[:])).Scan(&monitor)
	return monitor, result.RowsAffected == 1, result.Error
}

// CompleteMonitor atomically fences stale workers, records aggregates and advances the schedule.
func (s *Store) CompleteMonitor(ctx context.Context, monitor Monitor, outcome CheckResult) (bool, error) {
	accepted := false
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		status := "down"
		if outcome.Error == nil && outcome.HTTPCode != nil && *outcome.HTTPCode == 200 {
			status = "up"
		}
		result := tx.Exec(`
			UPDATE monitors SET status = ?, last_checked_at = ?, last_http_code = ?, last_error = ?,
				next_check_at = next_check_at + (
					floor(greatest(0, extract(epoch FROM (clock_timestamp() - next_check_at))) / interval_seconds) + 1
				) * interval_seconds * interval '1 second', lease_token = NULL, lease_until = NULL
			WHERE id = ? AND version = ? AND lease_token = ? AND lease_until > clock_timestamp()`,
			status, outcome.CheckedAt, outcome.HTTPCode, outcome.Error, monitor.ID, monitor.Version, monitor.LeaseToken)
		if result.Error != nil || result.RowsAffected == 0 {
			return result.Error
		}
		successful := 0
		if status == "up" {
			successful = 1
		}
		for _, resolution := range []int{60, 3600} {
			start := outcome.CheckedAt.UTC().Truncate(time.Duration(resolution) * time.Second)
			if err := tx.Exec(`
				INSERT INTO monitor_buckets (monitor_id, resolution, bucket_start, total, successful)
				VALUES (?, ?, ?, 1, ?)
				ON CONFLICT (monitor_id, resolution, bucket_start) DO UPDATE SET
					total = monitor_buckets.total + 1, successful = monitor_buckets.successful + EXCLUDED.successful`,
				monitor.ID, resolution, start, successful).Error; err != nil {
				return err
			}
		}
		accepted = true
		return nil
	})
	return accepted && err == nil, err
}

// PruneMonitorHistory removes a bounded batch; simultaneous cleaners safely skip locked rows.
func (s *Store) PruneMonitorHistory(ctx context.Context) (int64, error) {
	result := s.db.WithContext(ctx).Exec(`
		WITH expired AS (
			SELECT monitor_id, resolution, bucket_start FROM monitor_buckets
			WHERE (resolution = 60 AND bucket_start < date_trunc('minute', clock_timestamp() - interval '24 hours', 'UTC'))
			OR (resolution = 3600 AND bucket_start < date_trunc('hour', clock_timestamp() - interval '30 days', 'UTC'))
			ORDER BY bucket_start FOR UPDATE SKIP LOCKED LIMIT 1000
		)
		DELETE FROM monitor_buckets b USING expired e
		WHERE b.monitor_id = e.monitor_id AND b.resolution = e.resolution AND b.bucket_start = e.bucket_start`)
	return result.RowsAffected, result.Error
}

type HistoryPoint struct {
	BucketStart time.Time `json:"bucket_start"`
	Total       int64     `json:"total"`
	Successful  int64     `json:"successful"`
	Percentage  *float64  `json:"percentage"`
}

type MonitorHistory struct {
	Monitor    Monitor        `json:"monitor"`
	Total      int64          `json:"total"`
	Successful int64          `json:"successful"`
	Percentage *float64       `json:"percentage"`
	Points     []HistoryPoint `json:"points"`
}

type HistoryResponse struct {
	Period      string           `json:"period"`
	From        time.Time        `json:"from"`
	To          time.Time        `json:"to"`
	StepSeconds int              `json:"step_seconds"`
	Items       []MonitorHistory `json:"items"`
}

// MonitorHistory returns an owner-scoped, consistent snapshot using one resolution per period.
func (s *Store) MonitorHistory(ctx context.Context, userID int64, ids []int64, period string) (HistoryResponse, error) {
	duration, step, resolution := 24*time.Hour, 300, 60
	switch period {
	case "7d":
		duration, step, resolution = 7*24*time.Hour, 3600, 3600
	case "30d":
		duration, step, resolution = 30*24*time.Hour, 10800, 3600
	}
	response := HistoryResponse{Period: period, StepSeconds: step, Items: []MonitorHistory{}}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SET TRANSACTION ISOLATION LEVEL REPEATABLE READ, READ ONLY").Error; err != nil {
			return err
		}
		var now time.Time
		if err := tx.Raw("SELECT now()").Scan(&now).Error; err != nil {
			return err
		}
		// Align to stored resolution so edge buckets are never silently dropped.
		response.From = now.UTC().Add(-duration).Truncate(time.Duration(resolution) * time.Second)
		response.To = now.UTC()
		monitors := []Monitor{}
		if err := tx.Where("user_id = ? AND id IN ?", userID, ids).Order("id DESC").Find(&monitors).Error; err != nil {
			return err
		}
		if len(monitors) != len(ids) {
			return ErrNotFound
		}
		rows := []struct {
			MonitorID int64
			HistoryPoint
		}{}
		if err := tx.Raw(`
			SELECT monitor_id, to_timestamp(floor(extract(epoch FROM bucket_start) / ?) * ?) AS bucket_start,
				sum(total) AS total, sum(successful) AS successful
			FROM monitor_buckets WHERE monitor_id IN ? AND resolution = ? AND bucket_start >= ? AND bucket_start <= ?
			GROUP BY monitor_id, 2 ORDER BY 2`, step, step, ids, resolution, response.From, now).Scan(&rows).Error; err != nil {
			return err
		}
		byID := map[int64]map[int64]HistoryPoint{}
		for _, row := range rows {
			if byID[row.MonitorID] == nil {
				byID[row.MonitorID] = map[int64]HistoryPoint{}
			}
			byID[row.MonitorID][row.BucketStart.Unix()] = row.HistoryPoint
		}
		for _, monitor := range monitors {
			item := MonitorHistory{Monitor: monitor, Points: []HistoryPoint{}}
			stepDuration := time.Duration(step) * time.Second
			for start := response.From.Truncate(stepDuration); !start.After(now); start = start.Add(stepDuration) {
				point := byID[monitor.ID][start.Unix()]
				point.BucketStart = start
				point.Percentage = percentage(point.Successful, point.Total)
				item.Points = append(item.Points, point)
				item.Total += point.Total
				item.Successful += point.Successful
			}
			item.Percentage = percentage(item.Successful, item.Total)
			response.Items = append(response.Items, item)
		}
		return nil
	})
	return response, err
}

func percentage(successful, total int64) *float64 {
	if total == 0 {
		return nil
	}
	value := 100 * float64(successful) / float64(total)
	return &value
}
