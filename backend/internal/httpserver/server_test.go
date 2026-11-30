package httpserver

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"apptime/backend/internal/auth"
)

type fakeAuth struct{ refresh string }

func (*fakeAuth) VerifyAccess(token string) (int64, error) {
	if token == "jwt" {
		return 1, nil
	}
	if token == "other" {
		return 2, nil
	}
	return 0, auth.ErrUnauthorized
}

func (*fakeAuth) Register(_ context.Context, email, name, password string) (auth.Tokens, error) {
	if email != "alice@example.com" || name != "Alice" || password != "password1" {
		return auth.Tokens{}, auth.ErrInvalidInput
	}
	return auth.Tokens{Access: "jwt", Refresh: "refresh"}, nil
}
func (*fakeAuth) Login(_ context.Context, email, password string) (auth.Tokens, error) {
	if email != "alice@example.com" || password != "password1" {
		return auth.Tokens{}, auth.ErrUnauthorized
	}
	return auth.Tokens{Access: "jwt", Refresh: "refresh"}, nil
}
func (f *fakeAuth) Refresh(_ context.Context, token string) (auth.Tokens, error) {
	f.refresh = token
	if token != "refresh" {
		return auth.Tokens{}, auth.ErrUnauthorized
	}
	return auth.Tokens{Access: "new-jwt", Refresh: "new-refresh"}, nil
}
func (*fakeAuth) Profile(_ context.Context, token string) (auth.Profile, error) {
	if token != "jwt" && token != "other" {
		return auth.Profile{}, auth.ErrUnauthorized
	}
	return auth.Profile{Name: "Alice", Email: "alice@example.com"}, nil
}
func (*fakeAuth) UpdateProfileAvatar(_ context.Context, token, name, avatarURL string) (auth.Profile, error) {
	if token != "jwt" {
		return auth.Profile{}, auth.ErrUnauthorized
	}
	if strings.TrimSpace(name) == "" {
		return auth.Profile{}, auth.ErrInvalidInput
	}
	return auth.Profile{Name: name, Email: "alice@example.com", AvatarURL: avatarURL}, nil
}
func (*fakeAuth) UpdateProfile(_ context.Context, token, name string) (auth.Profile, error) {
	if token != "jwt" {
		return auth.Profile{}, auth.ErrUnauthorized
	}
	if name == "" {
		return auth.Profile{}, auth.ErrInvalidInput
	}
	return auth.Profile{Name: name, Email: "alice@example.com"}, nil
}
func (f *fakeAuth) Logout(_ context.Context, token string) error { f.refresh = token; return nil }

func TestEndpointsAndCookies(t *testing.T) {
	service := &fakeAuth{}
	handler := New(service, "http://localhost:3000")
	for _, tc := range []struct {
		path, body string
		status     int
	}{
		{"/auth/register", `{"email":"alice@example.com","name":"Alice","password":"password1"}`, 201},
		{"/auth/login", `{"email":"alice@example.com","password":"password1"}`, 200},
	} {
		req := httptest.NewRequest("POST", tc.path, strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://localhost:3000")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		resp := w.Result()
		if resp.StatusCode != tc.status {
			t.Fatalf("%s: %d: %s", tc.path, resp.StatusCode, w.Body.String())
		}
		if resp.Header.Get("Access-Control-Allow-Origin") != "http://localhost:3000" || resp.Header.Get("Access-Control-Allow-Credentials") != "true" {
			t.Fatal("missing CORS credentials")
		}
		var body map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["access_token"] != "jwt" || body["expires_in"] != float64(86400) || body["refresh_token"] != nil {
			t.Fatalf("wrong response: %v", body)
		}
		cookies := resp.Cookies()
		if len(cookies) != 1 {
			t.Fatalf("cookies: %v", cookies)
		}
		c := cookies[0]
		if c.Name != "refresh_token" || c.Value != "refresh" || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteNoneMode || c.Path != "/auth/refresh" || c.MaxAge != int(auth.RefreshTTL.Seconds()) {
			t.Fatalf("invalid cookie: %+v", c)
		}
	}
	req := httptest.NewRequest("POST", "/auth/refresh", nil)
	req.Header.Set("Origin", "http://localhost:3000")
	req.AddCookie(&http.Cookie{Name: "refresh_token", Value: "refresh"})
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != 200 || service.refresh != "refresh" || len(w.Result().Cookies()) != 1 || w.Result().Cookies()[0].Value != "new-refresh" || !strings.Contains(w.Body.String(), "new-jwt") {
		t.Fatalf("refresh: %d %s", w.Code, w.Body.String())
	}
}

func TestCORSAndInvalidRequests(t *testing.T) {
	handler := New(&fakeAuth{}, "http://localhost:3000")
	for _, tc := range []struct {
		method, path, origin, contentType, body, requestMethod string
		status                                                 int
	}{
		{"OPTIONS", "/auth/register", "http://localhost:3000", "", "", "POST", 204},
		{"OPTIONS", "/auth/register", "http://evil.example", "", "", "POST", 403},
		{"OPTIONS", "/auth/register", "http://localhost:3000", "", "", "GET", 403},
		{"POST", "/auth/refresh", "http://evil.example", "", "", "", 403},
		{"POST", "/auth/refresh", "", "", "", "", 403},
		{"POST", "/auth/refresh", "http://localhost:3000", "", "", "", 401},
		{"POST", "/auth/login", "http://localhost:3000", "text/plain", "{}", "", 415},
		{"POST", "/auth/login", "http://localhost:3000", "application/json", "{}{}", "", 400},
		{"POST", "/auth/login", "http://localhost:3000", "application/json", `{"other":"value"}`, "", 400},
		{"POST", "/auth/login", "http://localhost:3000", "application/json", `{"email":"alice@example.com","password":"bad"}`, "", 401},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		req.Header.Set("Origin", tc.origin)
		req.Header.Set("Content-Type", tc.contentType)
		req.Header.Set("Access-Control-Request-Method", tc.requestMethod)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != tc.status {
			t.Errorf("%s %s origin %q: got %d, want %d", tc.method, tc.path, tc.origin, w.Code, tc.status)
		}
		if tc.origin == "http://evil.example" && w.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Error("allowed untrusted origin")
		}
		if tc.status == 204 && (w.Header().Get("Access-Control-Allow-Methods") != "POST" || w.Header().Get("Access-Control-Allow-Headers") != "Content-Type, Authorization") {
			t.Error("invalid preflight headers")
		}
	}
}

func TestProfileAndLogout(t *testing.T) {
	service := &fakeAuth{}
	handler := New(service, "http://localhost:3000")
	req := httptest.NewRequest("POST", "/auth/profile", nil)
	req.Header.Set("Authorization", "Bearer jwt")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "alice@example.com") {
		t.Fatalf("profile: %d %s", w.Code, w.Body.String())
	}
	req = httptest.NewRequest("POST", "/auth/profile", nil)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != 401 {
		t.Fatalf("unauthorized profile: %d", w.Code)
	}
	req = httptest.NewRequest("POST", "/auth/refresh/logout", nil)
	req.Header.Set("Origin", "http://localhost:3000")
	req.AddCookie(&http.Cookie{Name: "refresh_token", Value: "refresh"})
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	cookies := w.Result().Cookies()
	if w.Code != 204 || service.refresh != "refresh" || len(cookies) != 1 || cookies[0].MaxAge >= 0 || cookies[0].Path != "/auth/refresh" {
		t.Fatalf("logout: %d %+v", w.Code, cookies)
	}
}

func TestUpdateProfile(t *testing.T) {
	handler := New(&fakeAuth{}, "http://localhost:3000")
	for _, tc := range []struct {
		token, contentType, body string
		status                   int
	}{
		{"Bearer jwt", "application/json", `{"name":"New name"}`, 200},
		{"", "application/json", `{"name":"New name"}`, 401},
		{"Bearer invalid", "application/json", `{"name":"New name"}`, 401},
		{"Bearer jwt", "application/json", `{"name":""}`, 400},
		{"Bearer jwt", "application/json", `{"name":"New name","email":"other@example.com"}`, 400},
		{"Bearer jwt", "text/plain", `{"name":"New name"}`, 415},
	} {
		req := httptest.NewRequest("POST", "/auth/profile/update", strings.NewReader(tc.body))
		req.Header.Set("Authorization", tc.token)
		req.Header.Set("Content-Type", tc.contentType)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != tc.status {
			t.Errorf("%q %q: got %d want %d", tc.token, tc.body, w.Code, tc.status)
		}
		if tc.status == 200 && (!strings.Contains(w.Body.String(), `"name":"New name"`) || w.Header().Get("Cache-Control") != "no-store") {
			t.Errorf("response: %s", w.Body.String())
		}
	}
}
