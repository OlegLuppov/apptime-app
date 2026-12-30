package httpserver

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"apptime/backend/internal/store"
)

type fakeHistory struct{ fakeMonitors }

func (f *fakeHistory) MonitorHistory(_ context.Context, userID int64, ids []int64, period string) (store.HistoryResponse, error) {
	if userID != 1 || len(ids) != 1 || ids[0] != 1 {
		return store.HistoryResponse{}, store.ErrNotFound
	}
	return store.HistoryResponse{Period: period, Items: []store.MonitorHistory{}}, nil
}

func TestHistoryEndpoint(t *testing.T) {
	repo := &fakeHistory{}
	handler := NewWithStorageDirs(&fakeAuth{}, "http://localhost:3000", t.TempDir(), t.TempDir(), repo)
	for _, tc := range []struct {
		token, body string
		want        int
	}{
		{"", `{"monitor_ids":[1],"period":"24h"}`, 401},
		{"jwt", `{"monitor_ids":[],"period":"24h"}`, 400},
		{"jwt", `{"monitor_ids":[1,1],"period":"24h"}`, 400},
		{"jwt", `{"monitor_ids":[0],"period":"24h"}`, 400},
		{"jwt", `{"monitor_ids":[1],"period":"year"}`, 400},
		{"other", `{"monitor_ids":[1],"period":"24h"}`, 404},
		{"jwt", `{"monitor_ids":[2],"period":"24h"}`, 404},
		{"jwt", `{"monitor_ids":[1],"period":"24h"}`, 200},
	} {
		req := httptest.NewRequest("POST", "/monitors/history", strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		if tc.token != "" {
			req.Header.Set("Authorization", "Bearer "+tc.token)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != tc.want {
			t.Fatalf("%s: %d %s", tc.body, w.Code, w.Body.String())
		}
	}
	ids := make([]int64, 26)
	for i := range ids {
		ids[i] = int64(i + 1)
	}
	body, _ := json.Marshal(historyRequest{MonitorIDs: ids, Period: "24h"})
	if (historyRequest{MonitorIDs: ids, Period: "24h"}).valid() {
		t.Fatalf("oversized batch accepted: %s", body)
	}
	repo.denied = true
	req := httptest.NewRequest("POST", "/monitors/history", strings.NewReader(`{"monitor_ids":[1],"period":"24h"}`))
	req.Header.Set("Authorization", "Bearer jwt")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != 429 || w.Header().Get("Retry-After") != "60" {
		t.Fatal("missing rate limit")
	}
}
