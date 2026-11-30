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
