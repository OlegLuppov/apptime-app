package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"apptime/backend/migrations"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func monitoringDB(t *testing.T) (*Store, *gorm.DB, int64) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	admin, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	adminSQL, _ := admin.DB()
	var random [8]byte
	if _, err := rand.Read(random[:]); err != nil {
		t.Fatal(err)
	}
	schema := "monitor_test_" + hex.EncodeToString(random[:])
	if err := admin.Exec(`CREATE SCHEMA "` + schema + `"`).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := admin.Exec(`DROP SCHEMA "` + schema + `" CASCADE`).Error; err != nil {
			t.Error(err)
		}
		adminSQL.Close()
	})
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	query := u.Query()
	query.Set("search_path", schema)
	u.RawQuery = query.Encode()
	db, err := gorm.Open(postgres.Open(u.String()), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(32)
	t.Cleanup(func() { sqlDB.Close() })
	for _, name := range []string{"001_auth", "002_avatar", "003_monitors", "004_monitor_intervals", "005_monitor_request_limits", "006_monitor_creations"} {
		data, err := os.ReadFile(filepath.Join("..", "..", "migrations", name+".sql"))
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(string(data)).Error; err != nil {
			t.Fatal(err)
		}
	}
	user := User{Email: "monitor@example.test", Name: "Monitoring", PasswordHash: "test"}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	// A pre-existing monitor must become due without losing its URL or interval.
	if err := db.Exec("INSERT INTO monitors (user_id, url, interval_seconds) VALUES (?, 'https://example.com', 5)", user.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := migrations.Apply(db); err != nil {
		t.Fatal(err)
	}
	if err := migrations.Apply(db); err != nil {
		t.Fatal(err)
	}
	var monitor Monitor
	if err := db.First(&monitor).Error; err != nil {
		t.Fatal(err)
	}
	if monitor.Version != 1 || monitor.Status != "unknown" || monitor.NextCheckAt.After(time.Now()) || monitor.IntervalSeconds != 5 {
		t.Fatalf("migration did not preserve/schedule monitor: %+v", monitor)
	}
	return New(db), db, user.ID
}

func TestMonitoringPersistence(t *testing.T) {
	repo, db, userID := monitoringDB(t)
	ctx := context.Background()
	var group sync.WaitGroup
	claims := make(chan Monitor, 8)
	for range 8 {
		group.Add(1)
		go func() {
			defer group.Done()
			monitor, found, err := repo.ClaimMonitor(ctx)
			if err != nil {
				t.Error(err)
			}
			if found {
				claims <- monitor
			}
		}()
	}
	group.Wait()
	close(claims)
	if len(claims) != 1 {
		t.Fatalf("claimed %d times", len(claims))
	}
	monitor := <-claims
	code := 200
	result := CheckResult{CheckedAt: time.Now().UTC(), HTTPCode: &code}
	accepted, err := repo.CompleteMonitor(ctx, monitor, result)
	if err != nil || !accepted {
		t.Fatalf("complete: %v %v", accepted, err)
	}
	accepted, err = repo.CompleteMonitor(ctx, monitor, result)
	if err != nil || accepted {
		t.Fatalf("duplicate accepted: %v %v", accepted, err)
	}
	var persisted Monitor
	if err := db.First(&persisted, monitor.ID).Error; err != nil {
		t.Fatal(err)
	}
	if persisted.Status != "up" || !persisted.NextCheckAt.After(time.Now()) || persisted.LeaseToken != nil {
		t.Fatalf("schedule: %+v", persisted)
	}
	for _, period := range []string{"24h", "7d", "30d"} {
		history, err := repo.MonitorHistory(ctx, userID, []int64{monitor.ID}, period)
		if err != nil {
			t.Fatal(err)
		}
		item := history.Items[0]
		if item.Total != 1 || item.Successful != 1 || item.Percentage == nil || *item.Percentage != 100 {
			t.Fatalf("history %s: %+v", period, item)
		}
		if item.Points[0].Percentage != nil {
			t.Fatal("empty bucket has a percentage")
		}
	}
	if _, err := repo.MonitorHistory(ctx, userID+1, []int64{monitor.ID}, "24h"); err != ErrNotFound {
		t.Fatalf("owner access: %v", err)
	}
	if err := db.Exec("UPDATE monitors SET next_check_at = now() - interval '1 day' WHERE id = ?", monitor.ID).Error; err != nil {
		t.Fatal(err)
	}
	old, found, err := repo.ClaimMonitor(ctx)
	if err != nil || !found {
		t.Fatalf("claim: %v", err)
	}
	if err := db.Exec("UPDATE monitors SET lease_until = now() - interval '1 second' WHERE id = ?", monitor.ID).Error; err != nil {
		t.Fatal(err)
	}
	reclaimed, found, err := repo.ClaimMonitor(ctx)
	if err != nil || !found || *old.LeaseToken == *reclaimed.LeaseToken {
		t.Fatalf("recovery: %v", err)
	}
	if accepted, err := repo.CompleteMonitor(ctx, old, result); err != nil || accepted {
		t.Fatalf("expired worker accepted: %v", err)
	}
	if accepted, err := repo.CompleteMonitor(ctx, reclaimed, result); err != nil || !accepted {
		t.Fatalf("recovered result: %v", err)
	}
	if err := db.First(&persisted, monitor.ID).Error; err != nil {
		t.Fatal(err)
	}
	if !persisted.NextCheckAt.After(time.Now()) || persisted.NextCheckAt.After(time.Now().Add(5*time.Second)) {
		t.Fatal("missed slots replayed")
	}
	updated, err := repo.UpdateMonitor(ctx, userID, monitor.ID, "https://changed.example", 60)
	if err != nil || updated.Version != 2 || updated.Status != "unknown" || updated.LastCheckedAt != nil {
		t.Fatalf("edit: %+v %v", updated, err)
	}
	active, found, err := repo.ClaimMonitor(ctx)
	if err != nil || !found {
		t.Fatal(err)
	}
	if _, err := repo.UpdateMonitor(ctx, userID, monitor.ID, "https://changed-again.example", 1); err != nil {
		t.Fatal(err)
	}
	if accepted, err := repo.CompleteMonitor(ctx, active, result); err != nil || accepted {
		t.Fatalf("old version accepted: %v", err)
	}
	history, err := repo.MonitorHistory(ctx, userID, []int64{monitor.ID}, "24h")
	if err != nil || history.Items[0].Total != 2 {
		t.Fatalf("edit erased/mixed late history: %v", err)
	}
	if err := repo.DeleteMonitor(ctx, userID, monitor.ID); err != nil {
		t.Fatal(err)
	}
	if accepted, err := repo.CompleteMonitor(ctx, active, result); err != nil || accepted {
		t.Fatal("deleted monitor resurrected")
	}
	var count int64
	if err := db.Table("monitor_buckets").Count(&count).Error; err != nil || count != 0 {
		t.Fatal("history not cascaded")
	}
}

func TestMonitoringAggregationAndRetention(t *testing.T) {
	repo, db, userID := monitoringDB(t)
	ctx := context.Background()
	var monitor Monitor
	if err := db.First(&monitor).Error; err != nil {
		t.Fatal(err)
	}
	minute := time.Now().UTC().Add(-10 * time.Minute).Truncate(5 * time.Minute)
	for i, counts := range [][2]int{{10, 9}, {1, 0}} {
		if err := db.Exec("INSERT INTO monitor_buckets VALUES (?, 60, ?, ?, ?)", monitor.ID, minute.Add(time.Duration(i)*time.Minute), counts[0], counts[1]).Error; err != nil {
			t.Fatal(err)
		}
	}
	history, err := repo.MonitorHistory(ctx, userID, []int64{monitor.ID}, "24h")
	if err != nil {
		t.Fatal(err)
	}
	item := history.Items[0]
	if item.Total != 11 || item.Successful != 9 || *item.Percentage < 81.8 || *item.Percentage > 81.9 {
		t.Fatal("unweighted aggregate")
	}
	for _, resolution := range []int{60, 3600} {
		if err := db.Exec("INSERT INTO monitor_buckets VALUES (?, ?, ?, 1, 0)", monitor.ID, resolution, time.Now().Add(-31*24*time.Hour)).Error; err != nil {
			t.Fatal(err)
		}
	}
	if count, err := repo.PruneMonitorHistory(ctx); err != nil || count != 2 {
		t.Fatalf("retention: %d %v", count, err)
	}
	if count, err := repo.PruneMonitorHistory(ctx); err != nil || count != 0 {
		t.Fatalf("retention repeat: %d %v", count, err)
	}
	// A failed aggregate write must roll back both the status and lease release.
	active, found, err := repo.ClaimMonitor(ctx)
	if err != nil || !found {
		t.Fatal(err)
	}
	if err := db.Exec("ALTER TABLE monitor_buckets ADD CONSTRAINT reject_test CHECK (total < 0) NOT VALID").Error; err != nil {
		t.Fatal(err)
	}
	code := 503
	if accepted, err := repo.CompleteMonitor(ctx, active, CheckResult{CheckedAt: time.Now(), HTTPCode: &code}); err == nil || accepted {
		t.Fatal("expected transactional rollback")
	}
	if err := db.First(&monitor).Error; err != nil {
		t.Fatal(err)
	}
	if monitor.Status != "unknown" || monitor.LeaseToken == nil {
		t.Fatal("partial result persisted")
	}
}

func TestMonitoringLoad(t *testing.T) {
	if os.Getenv("TEST_MONITOR_LOAD") != "1" {
		t.Skip("set TEST_MONITOR_LOAD=1 to run 100 checks/second load test")
	}
	repo, db, userID := monitoringDB(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	defer server.Close()
	if err := db.Exec("DELETE FROM monitors").Error; err != nil {
		t.Fatal(err)
	}
	monitors := make([]Monitor, 1000)
	for i := range monitors {
		monitors[i] = Monitor{UserID: userID, URL: server.URL, IntervalSeconds: 3600}
	}
	if err := db.CreateInBatches(monitors, 100).Error; err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	started := time.Now()
	var group sync.WaitGroup
	var maxDelay time.Duration
	var mutex sync.Mutex
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for range 1000 {
		scheduled := <-ticker.C
		group.Add(1)
		go func() {
			defer group.Done()
			monitor, found, err := repo.ClaimMonitor(ctx)
			if err != nil || !found {
				t.Errorf("load claim: %v", err)
				return
			}
			response, err := server.Client().Get(monitor.URL)
			if err != nil {
				t.Error(err)
				return
			}
			response.Body.Close()
			code := response.StatusCode
			accepted, err := repo.CompleteMonitor(ctx, monitor, CheckResult{CheckedAt: time.Now(), HTTPCode: &code})
			if err != nil || !accepted {
				t.Errorf("load save: %v", err)
			}
			mutex.Lock()
			if delay := time.Since(scheduled); delay > maxDelay {
				maxDelay = delay
			}
			mutex.Unlock()
		}()
	}
	group.Wait()
	var total int64
	if err := db.Table("monitor_buckets").Where("resolution = 60").Select("coalesce(sum(total), 0)").Scan(&total).Error; err != nil {
		t.Fatal(err)
	}
	if total != 1000 {
		t.Fatalf("load lost results: %d", total)
	}
	t.Logf("1000 checks: elapsed=%s max_completion_delay=%s", time.Since(started), maxDelay)
	if time.Since(started) > 15*time.Second {
		t.Fatal("100 checks/second target not sustained")
	}
}
