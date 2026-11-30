package integration

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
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
	if err := migrations.Apply(db); err != nil {
		t.Fatalf("upgrade existing database: %v", err)
	}
	if err := migrations.Apply(db); err != nil {
		t.Fatalf("repeat migration: %v", err)
	}
	var existing store.User
	if err := db.Where("email = ?", "existing@example.com").First(&existing).Error; err != nil || existing.Name != "Existing" || existing.AvatarURL != "" {
		t.Fatalf("existing user after migration: %+v %v", existing, err)
	}
	service, err := auth.New(store.New(db), []byte("01234567890123456789012345678901"))
	if err != nil {
		t.Fatal(err)
	}
	handler := httpserver.NewWithAvatarDir(service, "http://localhost:3000", t.TempDir())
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
