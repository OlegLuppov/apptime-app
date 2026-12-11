package integration

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"apptime/backend/internal/auth"
	"apptime/backend/internal/httpserver"
	"apptime/backend/internal/store"
	"apptime/backend/migrations"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestAuthWithPostgres(t *testing.T) {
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
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := gorm.Open(postgres.Open(u.String()), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	sqlDB.SetMaxOpenConns(20)
	migration, err := os.ReadFile(filepath.Join("..", "..", "migrations", "001_auth.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(string(migration)).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO users (email, name, password_hash) VALUES ('existing@example.com', 'Existing', 'hash')`).Error; err != nil {
		t.Fatal(err)
	}
	legacyMigration, err := os.ReadFile(filepath.Join("..", "..", "migrations", "003_monitors.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(string(legacyMigration)).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO monitors (user_id, url, interval_seconds) SELECT id, 'https://legacy.example', 60 FROM users WHERE email = 'existing@example.com'`).Error; err != nil {
		t.Fatal(err)
	}
	migrationResults := make(chan error, 4)
	for i := 0; i < cap(migrationResults); i++ {
		go func() { migrationResults <- migrations.Apply(db) }()
	}
	for i := 0; i < cap(migrationResults); i++ {
		if err := <-migrationResults; err != nil {
			t.Fatalf("concurrent migration: %v", err)
		}
	}
	if err := migrations.Apply(db); err != nil {
		t.Fatalf("repeat migration: %v", err)
	}
	var seededCreations int64
	if err := db.Raw(`SELECT count(*) FROM monitor_creations WHERE user_id = (SELECT id FROM users WHERE email = 'existing@example.com')`).Scan(&seededCreations).Error; err != nil || seededCreations != 1 {
		t.Fatalf("seeded creations: %d %v", seededCreations, err)
	}
	var legacyCount int64
	if err := db.Raw(`SELECT count(*) FROM monitors WHERE url = 'https://legacy.example' AND interval_seconds = 60`).Scan(&legacyCount).Error; err != nil || legacyCount != 1 {
		t.Fatalf("legacy monitor: %d %v", legacyCount, err)
	}
	var existing store.User
	if err := db.Where("email = ?", "existing@example.com").First(&existing).Error; err != nil || existing.Name != "Existing" || existing.AvatarURL != "" {
		t.Fatalf("existing user after migration: %+v %v", existing, err)
	}
	repo := store.New(db)
	testMonitorLimits(t, db, repo)
	service, err := auth.New(repo, []byte("01234567890123456789012345678901"))
	if err != nil {
		t.Fatal(err)
	}
	handler := httpserver.NewWithStorageDirs(service, "http://localhost:3000", t.TempDir(), t.TempDir(), repo)
	request := func(path string, body []byte, cookie *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", path, bytes.NewReader(body))
		req.Header.Set("Origin", "http://localhost:3000")
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		return response
	}
	register := []byte(`{"email":"Alice@example.com","name":"Alice","password":"password1"}`)
	w := request("/auth/register", register, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("register: %d %s", w.Code, w.Body.String())
	}
	var response struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if _, err := service.VerifyAccess(response.AccessToken); err != nil {
		t.Fatal(err)
	}
	profileRequest := func(path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", path, bytes.NewBufferString(body))
		req.Header.Set("Authorization", "Bearer "+response.AccessToken)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		result := httptest.NewRecorder()
		handler.ServeHTTP(result, req)
		return result
	}
	empty := profileRequest("/monitors/list", "")
	if empty.Code != http.StatusOK || strings.TrimSpace(empty.Body.String()) != "[]" {
		t.Fatalf("empty monitors: %d %s", empty.Code, empty.Body.String())
	}
	created := profileRequest("/monitors", `{"url":"https://example.com/path","interval_seconds":420}`)
	var monitor store.Monitor
	if err := json.Unmarshal(created.Body.Bytes(), &monitor); created.Code != http.StatusCreated || err != nil || monitor.ID == 0 || monitor.URL != "https://example.com/path" || monitor.IntervalSeconds != 420 {
		t.Fatalf("create monitor: %d %+v %v", created.Code, monitor, err)
	}
	listed := profileRequest("/monitors/list", "")
	var monitors []store.Monitor
	if err := json.Unmarshal(listed.Body.Bytes(), &monitors); listed.Code != http.StatusOK || err != nil || len(monitors) != 1 || monitors[0].ID != monitor.ID {
		t.Fatalf("list monitors: %d %+v %v", listed.Code, monitors, err)
	}
	other := request("/auth/register", []byte(`{"email":"other@example.com","name":"Other","password":"password1"}`), nil)
	var otherTokens struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(other.Body.Bytes(), &otherTokens); other.Code != http.StatusCreated || err != nil {
		t.Fatalf("register other: %d %v", other.Code, err)
	}
	otherReq := httptest.NewRequest("POST", "/monitors/list", nil)
	otherReq.Header.Set("Authorization", "Bearer "+otherTokens.AccessToken)
	otherList := httptest.NewRecorder()
	handler.ServeHTTP(otherList, otherReq)
	if err := json.Unmarshal(otherList.Body.Bytes(), &monitors); otherList.Code != http.StatusOK || err != nil || len(monitors) != 0 {
		t.Fatalf("other user's monitors: %d %+v %v", otherList.Code, monitors, err)
	}
	deletePath := "/monitors/" + strconv.FormatInt(monitor.ID, 10) + "/delete"
	otherDelete := httptest.NewRequest("POST", deletePath, nil)
	otherDelete.Header.Set("Authorization", "Bearer "+otherTokens.AccessToken)
	otherDeleteResponse := httptest.NewRecorder()
	handler.ServeHTTP(otherDeleteResponse, otherDelete)
	if otherDeleteResponse.Code != http.StatusNotFound {
		t.Fatalf("delete other user's monitor: %d", otherDeleteResponse.Code)
	}
	deleted := profileRequest(deletePath, "")
	if deleted.Code != http.StatusNoContent {
		t.Fatalf("delete monitor: %d %s", deleted.Code, deleted.Body.String())
	}
	listed = profileRequest("/monitors/list", "")
	if listed.Code != http.StatusOK || strings.TrimSpace(listed.Body.String()) != "[]" {
		t.Fatalf("list after deletion: %d %s", listed.Code, listed.Body.String())
	}
	if repeated := profileRequest(deletePath, ""); repeated.Code != http.StatusNotFound {
		t.Fatalf("repeat deletion: %d", repeated.Code)
	}
	updated := profileRequest("/auth/profile/update", `{"name":"Алиса"}`)
	if updated.Code != http.StatusOK {
		t.Fatalf("update profile: %d %s", updated.Code, updated.Body.String())
	}
	loaded := profileRequest("/auth/profile", "")
	var profile auth.Profile
	if loaded.Code != http.StatusOK {
		t.Fatalf("load profile: %d %s", loaded.Code, loaded.Body.String())
	}
	if err := json.Unmarshal(loaded.Body.Bytes(), &profile); err != nil || profile.Name != "Алиса" || profile.Email != "alice@example.com" {
		t.Fatalf("saved profile: %+v %v", profile, err)
	}
	updated = profileRequest("/auth/profile/update", `{"name":"Олег Л"}`)
	if updated.Code != http.StatusOK {
		t.Fatalf("update with space: %d %s", updated.Code, updated.Body.String())
	}
	if err := json.Unmarshal(updated.Body.Bytes(), &profile); err != nil || profile.Name != "Олег Л" {
		t.Fatalf("update response: %+v %v", profile, err)
	}
	loaded = profileRequest("/auth/profile", "")
	if err := json.Unmarshal(loaded.Body.Bytes(), &profile); loaded.Code != http.StatusOK || err != nil || profile.Name != "Олег Л" {
		t.Fatalf("saved profile with space: %+v %v", profile, err)
	}
	var imageData bytes.Buffer
	if err := png.Encode(&imageData, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	var uploadBody bytes.Buffer
	form := multipart.NewWriter(&uploadBody)
	part, err := form.CreateFormFile("file", "avatar.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(imageData.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	upload := httptest.NewRequest("POST", "/files", &uploadBody)
	upload.Header.Set("Content-Type", form.FormDataContentType())
	upload.Header.Set("Authorization", "Bearer "+response.AccessToken)
	uploaded := httptest.NewRecorder()
	handler.ServeHTTP(uploaded, upload)
	var file struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(uploaded.Body.Bytes(), &file); uploaded.Code != http.StatusCreated || err != nil || file.URL == "" {
		t.Fatalf("upload: %d %+v %v", uploaded.Code, file, err)
	}
	body, err := json.Marshal(map[string]string{"name": "С аватаром", "file_url": file.URL})
	if err != nil {
		t.Fatal(err)
	}
	updated = profileRequest("/auth/profile/avatar/from-file", string(body))
	if err := json.Unmarshal(updated.Body.Bytes(), &profile); updated.Code != http.StatusOK || err != nil || profile.Name != "С аватаром" || profile.AvatarURL == "" {
		t.Fatalf("apply avatar: %d %+v %v", updated.Code, profile, err)
	}
	avatarPath := profile.AvatarURL
	loaded = profileRequest("/auth/profile", "")
	if err := json.Unmarshal(loaded.Body.Bytes(), &profile); loaded.Code != http.StatusOK || err != nil || profile.AvatarURL != avatarPath {
		t.Fatalf("stored avatar: %+v %v", profile, err)
	}
	served := httptest.NewRecorder()
	handler.ServeHTTP(served, httptest.NewRequest("GET", avatarPath, nil))
	if served.Code != http.StatusOK {
		t.Fatalf("serve avatar: %d", served.Code)
	}
	updated = profileRequest("/auth/profile/update", "{\"name\":\"После загрузки\"}")
	if err := json.Unmarshal(updated.Body.Bytes(), &profile); updated.Code != http.StatusOK || err != nil || profile.AvatarURL != avatarPath {
		t.Fatalf("name update lost avatar: %+v %v", profile, err)
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("register cookie: %v", cookies)
	}
	initial := cookies[0]
	if w = request("/auth/register", register, nil); w.Code != http.StatusConflict {
		t.Fatalf("duplicate registration: %d %s", w.Code, w.Body.String())
	}
	if w = request("/auth/login", []byte(`{"email":"alice@example.com","password":"wrongpass"}`), nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("wrong password: %d", w.Code)
	}
	if w = request("/auth/login", []byte(`{"email":"alice@example.com","password":"password1"}`), nil); w.Code != http.StatusOK {
		t.Fatalf("login: %d %s", w.Code, w.Body.String())
	}

	var wg sync.WaitGroup
	results := make(chan *httptest.ResponseRecorder, 6)
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); results <- request("/auth/refresh", nil, initial) }()
	}
	wg.Wait()
	close(results)
	success := 0
	var rotated *http.Cookie
	for result := range results {
		if result.Code == http.StatusOK {
			success++
			cookies := result.Result().Cookies()
			if len(cookies) != 1 {
				t.Fatal("missing rotated cookie")
			}
			rotated = cookies[0]
		} else if result.Code != http.StatusUnauthorized {
			t.Fatalf("refresh: %d %s", result.Code, result.Body.String())
		}
	}
	if success != 1 || rotated.Value == initial.Value {
		t.Fatalf("successful rotations: %d", success)
	}
	if w = request("/auth/refresh", nil, initial); w.Code != http.StatusUnauthorized {
		t.Fatalf("replay: %d", w.Code)
	}
	if w = request("/auth/refresh", nil, rotated); w.Code != http.StatusOK {
		t.Fatalf("rotated cookie: %d %s", w.Code, w.Body.String())
	}
	current := w.Result().Cookies()[0]
	if w = request("/auth/refresh/logout", nil, current); w.Code != http.StatusNoContent {
		t.Fatalf("logout: %d %s", w.Code, w.Body.String())
	}
	if w = request("/auth/refresh", nil, current); w.Code != http.StatusUnauthorized {
		t.Fatalf("refresh after logout: %d", w.Code)
	}
}

func testMonitorLimits(t *testing.T, db *gorm.DB, repo *store.Store) {
	t.Helper()
	ctx := context.Background()
	t.Run("deletion preserves creation rate and ownership", func(t *testing.T) {
		owner := store.User{Email: "owner-monitor@example.com", Name: "owner", PasswordHash: "hash"}
		other := store.User{Email: "other-monitor@example.com", Name: "other", PasswordHash: "hash"}
		if err := db.Create(&owner).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&other).Error; err != nil {
			t.Fatal(err)
		}
		var first store.Monitor
		for i := 0; i < store.MonitorRatePerMinute; i++ {
			item := store.Monitor{UserID: owner.ID, URL: "https://example.com", IntervalSeconds: 60}
			if err := repo.CreateMonitor(ctx, &item); err != nil {
				t.Fatal(err)
			}
			if i == 0 {
				first = item
			}
		}
		if _, err := repo.UpdateMonitor(ctx, other.ID, first.ID, "https://other.example", 5); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("other update: %v", err)
		}
		if err := repo.DeleteMonitor(ctx, other.ID, first.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("other delete: %v", err)
		}
		updated, err := repo.UpdateMonitor(ctx, owner.ID, first.ID, "https://new.example", 420)
		if err != nil || updated.ID != first.ID || updated.URL != "https://new.example" || updated.IntervalSeconds != 420 || !updated.CreatedAt.Equal(first.CreatedAt) {
			t.Fatalf("update: %+v %v", updated, err)
		}
		if err := repo.DeleteMonitor(ctx, owner.ID, first.ID); err != nil {
			t.Fatal(err)
		}
		if err := repo.CreateMonitor(ctx, &store.Monitor{UserID: owner.ID, URL: "https://example.com", IntervalSeconds: 60}); !errors.Is(err, store.ErrMonitorRate) {
			t.Fatalf("rate after deletion: %v", err)
		}
		if err := db.Exec(`UPDATE monitor_creations SET created_at = clock_timestamp() - interval '2 minutes' WHERE user_id = ?`, owner.ID).Error; err != nil {
			t.Fatal(err)
		}
		if err := repo.CreateMonitor(ctx, &store.Monitor{UserID: owner.ID, URL: "https://example.com", IntervalSeconds: 60}); err != nil {
			t.Fatalf("create after window: %v", err)
		}
	})
	t.Run("request rate across concurrent calls", func(t *testing.T) {
		user := store.User{Email: "request-rate@example.com", Name: "rate", PasswordHash: "hash"}
		if err := db.Create(&user).Error; err != nil {
			t.Fatal(err)
		}
		type result struct {
			allowed bool
			err     error
		}
		results := make(chan result, store.MonitorRequestsPerMinute+10)
		for i := 0; i < cap(results); i++ {
			go func() { allowed, err := repo.AllowMonitorRequest(ctx, user.ID); results <- result{allowed, err} }()
		}
		allowedCount := 0
		for i := 0; i < cap(results); i++ {
			r := <-results
			if r.err != nil {
				t.Fatal(r.err)
			}
			if r.allowed {
				allowedCount++
			}
		}
		if allowedCount != store.MonitorRequestsPerMinute {
			t.Fatalf("allowed %d requests", allowedCount)
		}
		if err := db.Exec(`UPDATE monitor_request_limits SET window_start = clock_timestamp() - interval '2 minutes' WHERE user_id = ?`, user.ID).Error; err != nil {
			t.Fatal(err)
		}
		if allowed, err := repo.AllowMonitorRequest(ctx, user.ID); err != nil || !allowed {
			t.Fatalf("new window: %v %v", allowed, err)
		}
	})
	for _, tc := range []struct {
		name                          string
		existing, requests, successes int
		want                          error
	}{
		{"rate", 0, 20, store.MonitorRatePerMinute, store.ErrMonitorRate},
		{"quota", store.MonitorQuota - 1, 2, 1, store.ErrMonitorQuota},
	} {
		t.Run(tc.name, func(t *testing.T) {
			user := store.User{Email: tc.name + "@example.com", Name: tc.name, PasswordHash: "hash"}
			if err := db.Create(&user).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Exec(`INSERT INTO monitors (user_id, url, interval_seconds, created_at) SELECT ?, 'https://old.example', 60, clock_timestamp() - interval '2 minutes' FROM generate_series(1, ?)`, user.ID, tc.existing).Error; err != nil {
				t.Fatal(err)
			}
			results := make(chan error, tc.requests)
			for i := 0; i < tc.requests; i++ {
				go func() {
					results <- repo.CreateMonitor(ctx, &store.Monitor{UserID: user.ID, URL: "https://new.example", IntervalSeconds: 60})
				}()
			}
			successes := 0
			for i := 0; i < tc.requests; i++ {
				if err := <-results; err == nil {
					successes++
				} else if !errors.Is(err, tc.want) {
					t.Fatalf("create: %v", err)
				}
			}
			if successes != tc.successes {
				t.Fatalf("created %d, want %d", successes, tc.successes)
			}
			first, err := repo.ListMonitors(ctx, user.ID, 0)
			if err != nil {
				t.Fatal(err)
			}
			if tc.name == "quota" {
				if len(first) != store.MonitorPageSize {
					t.Fatalf("first page: %d", len(first))
				}
				second, err := repo.ListMonitors(ctx, user.ID, first[len(first)-1].ID)
				if err != nil || len(second) != store.MonitorPageSize || second[0].ID >= first[len(first)-1].ID {
					t.Fatalf("second page: %+v %v", second, err)
				}
			}
		})
	}
}
