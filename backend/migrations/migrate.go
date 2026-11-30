package migrations

import (
	_ "embed"
	"fmt"

	"gorm.io/gorm"
)

//go:embed 002_avatar.sql
var avatarSQL string

// Apply upgrades an existing authentication schema before serving requests.
func Apply(db *gorm.DB) error {
	var exists bool
	if err := db.Raw(`SELECT EXISTS (SELECT 1 FROM pg_attribute WHERE attrelid = to_regclass('users') AND attname = 'avatar_url' AND NOT attisdropped)`).Scan(&exists).Error; err != nil {
		return fmt.Errorf("check avatar migration: %w", err)
	}
	if !exists {
		if err := db.Exec(avatarSQL).Error; err != nil {
			return fmt.Errorf("apply avatar migration: %w", err)
		}
	}
	return nil
}
