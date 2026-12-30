package migrations

import (
	_ "embed"
	"fmt"

	"gorm.io/gorm"
)

//go:embed 002_avatar.sql
var avatarSQL string

//go:embed 003_monitors.sql
var monitorsSQL string

//go:embed 004_monitor_intervals.sql
var monitorIntervalsSQL string

//go:embed 005_monitor_request_limits.sql
var monitorRequestLimitsSQL string

//go:embed 006_monitor_creations.sql
var monitorCreationsSQL string

//go:embed 007_monitoring.sql
var monitoringSQL string

// Apply upgrades an existing authentication schema before serving requests.
func Apply(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		// All instances must hold the same database-wide lock until commit.
		if err := tx.Exec(`SELECT pg_advisory_xact_lock(1095782477)`).Error; err != nil {
			return fmt.Errorf("lock migrations: %w", err)
		}
		if err := tx.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (version TEXT PRIMARY KEY)`).Error; err != nil {
			return fmt.Errorf("create migration history: %w", err)
		}
		for _, migration := range []struct{ version, sql string }{
			{"002_avatar", avatarSQL},
			{"003_monitors", monitorsSQL},
			{"004_monitor_intervals", monitorIntervalsSQL},
			{"005_monitor_request_limits", monitorRequestLimitsSQL},
			{"006_monitor_creations", monitorCreationsSQL},
			{"007_monitoring", monitoringSQL},
		} {
			var applied bool
			if err := tx.Raw(`SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version = ?)`, migration.version).Scan(&applied).Error; err != nil {
				return fmt.Errorf("check migration %s: %w", migration.version, err)
			}
			if applied {
				continue
			}
			if err := tx.Exec(migration.sql).Error; err != nil {
				return fmt.Errorf("apply migration %s: %w", migration.version, err)
			}
			if err := tx.Exec(`INSERT INTO schema_migrations (version) VALUES (?)`, migration.version).Error; err != nil {
				return fmt.Errorf("record migration %s: %w", migration.version, err)
			}
		}
		return nil
	})
}
