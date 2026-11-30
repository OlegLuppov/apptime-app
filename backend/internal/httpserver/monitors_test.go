package httpserver

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"apptime/backend/internal/store"
)

type fakeMonitors struct{ items []store.Monitor }

func (f *fakeMonitors) CreateMonitor(_ context.Context, monitor *store.Monitor) error {
	monitor.ID = int64(len(f.items) + 1)
	f.items = append(f.items, *monitor)
	return nil
}
func (f *fakeMonitors) ListMonitors(_ context.Context, userID int64) ([]store.Monitor, error) {
	items := []store.Monitor{}
	for _, item := range f.items {
		if item.UserID == userID {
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
