package httpserver

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"apptime/backend/internal/store"
)

type fakeMonitors struct {
	items     []store.Monitor
	denied    bool
	createErr error
}

func (f *fakeMonitors) AllowMonitorRequest(context.Context, int64) (bool, error) {
	return !f.denied, nil
}

func (f *fakeMonitors) CreateMonitor(_ context.Context, monitor *store.Monitor) error {
	if f.createErr != nil {
		return f.createErr
	}
	monitor.ID = int64(len(f.items) + 1)
	f.items = append(f.items, *monitor)
	return nil
}

func (f *fakeMonitors) UpdateMonitor(_ context.Context, userID, id int64, url string, interval int) (store.Monitor, error) {
	for i := range f.items {
		if f.items[i].UserID == userID && f.items[i].ID == id {
			f.items[i].URL = url
			f.items[i].IntervalSeconds = interval
			return f.items[i], nil
		}
	}
	return store.Monitor{}, store.ErrNotFound
}

func (f *fakeMonitors) DeleteMonitor(_ context.Context, userID, id int64) error {
	for i, item := range f.items {
		if item.UserID == userID && item.ID == id {
			f.items = append(f.items[:i], f.items[i+1:]...)
			return nil
		}
	}
	return store.ErrNotFound
}

func TestUpdateDeleteMonitor(t *testing.T) {
	repo := &fakeMonitors{items: []store.Monitor{{ID: 1, UserID: 1, URL: "https://old.example", IntervalSeconds: 60}}}
	handler := NewWithStorageDirs(&fakeAuth{}, "http://localhost:3000", t.TempDir(), t.TempDir(), repo)
	request := func(path, token, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w
	}
	body := `{"url":" https://new.example ","interval_seconds":420}`
	for _, tc := range []struct {
		path, token, body string
		status            int
	}{
		{"/monitors/1/update", "", body, 401},
		{"/monitors/invalid/update", "jwt", body, 400},
		{"/monitors/0/delete", "jwt", "", 400},
		{"/monitors/1/update", "other", body, 404},
		{"/monitors/1/delete", "other", "", 404},
		{"/monitors/999/delete", "jwt", "", 404},
		{"/monitors/1/update", "jwt", `{"url":"ftp://example.com","interval_seconds":60}`, 400},
		{"/monitors/1/update", "jwt", `{"url":"https://example.com","interval_seconds":0}`, 400},
		{"/monitors/1/update", "jwt", body, 200},
	} {
		w := request(tc.path, tc.token, tc.body)
		if w.Code != tc.status {
			t.Errorf("%s: got %d want %d: %s", tc.path, w.Code, tc.status, w.Body.String())
		}
	}
	if repo.items[0].URL != "https://new.example" || repo.items[0].IntervalSeconds != 420 {
		t.Fatalf("updated monitor: %+v", repo.items[0])
	}
	repo.denied = true
	if w := request("/monitors/1/delete", "jwt", ""); w.Code != 429 || w.Header().Get("Retry-After") != "60" {
		t.Fatalf("request limit: %d", w.Code)
	}
	repo.denied = false
	if w := request("/monitors/1/delete", "jwt", ""); w.Code != 204 || len(repo.items) != 0 {
		t.Fatalf("delete: %d %+v", w.Code, repo.items)
	}
	if w := request("/monitors/1/delete", "jwt", ""); w.Code != 404 {
		t.Fatalf("repeated delete: %d", w.Code)
	}
}

func TestMonitorLimitsAndCursor(t *testing.T) {
	repo := &fakeMonitors{}
	handler := NewWithStorageDirs(&fakeAuth{}, "http://localhost:3000", t.TempDir(), t.TempDir(), repo)
	request := func(path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer jwt")
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w
	}
	body := `{"url":"https://example.com","interval_seconds":60}`
	repo.createErr = store.ErrMonitorQuota
	if w := request("/monitors", body); w.Code != 409 {
		t.Fatalf("quota: %d", w.Code)
	}
	repo.createErr = store.ErrMonitorRate
	if w := request("/monitors", body); w.Code != 429 || w.Header().Get("Retry-After") != "60" {
		t.Fatalf("creation rate: %d", w.Code)
	}
	repo.denied = true
	if w := request("/monitors/list", ""); w.Code != 429 || w.Header().Get("Retry-After") != "60" {
		t.Fatalf("request rate: %d", w.Code)
	}
	repo.denied = false
	for _, cursor := range []string{"-1", "0", "abc", "9223372036854775808"} {
		if w := request("/monitors/list?before="+cursor, ""); w.Code != 400 {
			t.Fatalf("cursor %q: %d", cursor, w.Code)
		}
	}
}
func (f *fakeMonitors) ListMonitors(_ context.Context, userID, before int64) ([]store.Monitor, error) {
	items := []store.Monitor{}
	for i := len(f.items) - 1; i >= 0 && len(items) < store.MonitorPageSize; i-- {
		item := f.items[i]
		if item.UserID == userID && (before == 0 || item.ID < before) {
			items = append(items, item)
		}
	}
	return items, nil
}

func TestMonitorEndpoints(t *testing.T) {
	repo := &fakeMonitors{}
	handler := NewWithStorageDirs(&fakeAuth{}, "http://localhost:3000", t.TempDir(), t.TempDir(), repo)
	for _, tc := range []struct {
		token, body string
		status      int
	}{
		{"", `{"url":"https://example.com","interval_seconds":5}`, 401},
		{"jwt", `{"url":"ftp://example.com","interval_seconds":5}`, 400},
		{"jwt", `{"url":"https://user:pass@example.com","interval_seconds":5}`, 400},
		{"jwt", `{"url":"https://example.com","interval_seconds":0}`, 400},
		{"jwt", `{"url":"https://example.com","interval_seconds":-1}`, 400},
		{"jwt", `{"url":"https://example.com","interval_seconds":2147483648}`, 400},
		{"jwt", `{"url":"https://example.com","interval_seconds":7}`, 201},
		{"jwt", `{"url":"https://example.com","interval_seconds":600}`, 201},
		{"jwt", `{"url":"https://example.com","interval_seconds":7200}`, 201},
		{"jwt", `{"url":"https://example.com","interval_seconds":5}`, 201},
		{"jwt", `{"url":"http://example.com","interval_seconds":60}`, 201},
		{"other", `{"url":"https://other.example","interval_seconds":3600}`, 201},
	} {
		req := httptest.NewRequest("POST", "/monitors", strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		if tc.token != "" {
			req.Header.Set("Authorization", "Bearer "+tc.token)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != tc.status {
			t.Errorf("%s: got %d want %d", tc.body, w.Code, tc.status)
		}
	}
	req := httptest.NewRequest("POST", "/monitors/list", nil)
	req.Header.Set("Authorization", "Bearer jwt")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != 200 || strings.Contains(w.Body.String(), "other.example") || !strings.Contains(w.Body.String(), "example.com") {
		t.Fatalf("list: %d %s", w.Code, w.Body.String())
	}
}
