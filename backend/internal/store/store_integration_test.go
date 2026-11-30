package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// TEST_DATABASE_URL must refer to a database where the test can create a temporary schema.
func TestPostgresIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	u, err := url.Parse(dsn)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		t.Fatal("TEST_DATABASE_URL must be a PostgreSQL URL")
	}
	admin, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	adminSQL, err := admin.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer adminSQL.Close()
	var random [8]byte
	if _, err := rand.Read(random[:]); err != nil {
		t.Fatal(err)
	}
	schema := "auth_test_" + hex.EncodeToString(random[:])
	if err := admin.Exec(`CREATE SCHEMA "` + schema + `"`).Error; err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := admin.Exec(`DROP SCHEMA "` + schema + `" CASCADE`).Error; err != nil {
			t.Errorf("drop test schema: %v", err)
		}
	}()
	query := u.Query()
	query.Set("search_path", schema)
	u.RawQuery = query.Encode()
	db, err := gorm.Open(postgres.Open(u.String()), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	migration, err := os.ReadFile(filepath.Join("..", "..", "migrations", "001_auth.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(string(migration)).Error; err != nil {
		t.Fatal(err)
	}
	migration, err = os.ReadFile(filepath.Join("..", "..", "migrations", "002_avatar.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(string(migration)).Error; err != nil {
		t.Fatal(err)
	}
	repo := New(db)
	ctx := context.Background()
	now := time.Now().UTC()
	user := User{Email: "alice@example.com", Name: "Alice", PasswordHash: "hash"}
	session := RefreshSession{TokenHash: "first", ExpiresAt: now.Add(time.Hour)}
	if err := repo.Register(ctx, &user, &session); err != nil {
		t.Fatal(err)
	}
	duplicate := User{Email: user.Email, Name: "Another", PasswordHash: "hash"}
	if err := repo.Register(ctx, &duplicate, &RefreshSession{TokenHash: "duplicate", ExpiresAt: now.Add(time.Hour)}); !errors.Is(err, ErrDuplicateEmail) {
		t.Fatalf("duplicate email: %v", err)
	}
	if found, err := repo.FindUserByEmail(ctx, user.Email); err != nil || found.ID != user.ID {
		t.Fatalf("find user: %v", err)
	}
	updated, err := repo.UpdateUserName(ctx, user.ID, "New name")
	if err != nil || updated.Name != "New name" || updated.Email != user.Email {
		t.Fatalf("update user: %+v %v", updated, err)
	}
	if found, err := repo.FindUserByID(ctx, user.ID); err != nil || found.Name != "New name" {
		t.Fatalf("stored name: %+v %v", found, err)
	}
	if _, err := repo.UpdateUserName(ctx, -1, "Name"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing user: %v", err)
	}

	// A failed insert must roll back consumption of the old token.
	if err := repo.CreateSession(ctx, &RefreshSession{UserID: user.ID, TokenHash: "collision", ExpiresAt: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.RotateSession(ctx, "first", now, &RefreshSession{TokenHash: "collision", ExpiresAt: now.Add(time.Hour)}); err == nil {
		t.Fatal("expected duplicate token hash error")
	}
	var count int64
	if err := db.Model(&RefreshSession{}).Where("token_hash = ?", "first").Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("rollback lost old token: count=%d err=%v", count, err)
	}

	var wg sync.WaitGroup
	results := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := repo.RotateSession(ctx, "first", now, &RefreshSession{TokenHash: "new" + strings.Repeat("x", i), ExpiresAt: now.Add(time.Hour)})
			results <- err
		}(i)
	}
	wg.Wait()
	close(results)
	success := 0
	for err := range results {
		if err == nil {
			success++
		} else if !errors.Is(err, ErrNotFound) {
			t.Fatalf("rotation: %v", err)
		}
	}
	if success != 1 {
		t.Fatalf("expected one successful rotation, got %d", success)
	}
	if err := repo.CreateSession(ctx, &RefreshSession{UserID: user.ID, TokenHash: "expired", ExpiresAt: now}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.RotateSession(ctx, "expired", now, &RefreshSession{TokenHash: "replacement", ExpiresAt: now.Add(time.Hour)}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired token: %v", err)
	}
}
