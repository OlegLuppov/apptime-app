package httpserver

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"strings"

	"apptime/backend/internal/httpresponse"
	"apptime/backend/internal/store"
)

type monitorStore interface {
	CreateMonitor(context.Context, *store.Monitor) error
	ListMonitors(context.Context, int64) ([]store.Monitor, error)
}

func monitorUser(w http.ResponseWriter, r *http.Request, service authService) (int64, bool) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if ok {
		id, err := service.VerifyAccess(token)
		if err == nil {
			return id, true
		}
	}
	httpresponse.Error(w, http.StatusUnauthorized, "unauthorized")
	return 0, false
}

func createMonitor(service authService, repo monitorStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := monitorUser(w, r, service)
		if !ok {
			return
		}
		var request struct {
			URL             string `json:"url"`
			IntervalSeconds int    `json:"interval_seconds"`
		}
		if !httpresponse.Decode(w, r, &request) {
			return
		}
		request.URL = strings.TrimSpace(request.URL)
		u, err := url.Parse(request.URL)
		if err != nil || len(request.URL) > 2048 || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || request.IntervalSeconds < 1 || request.IntervalSeconds > 2147483647 {
			httpresponse.Error(w, http.StatusBadRequest, "invalid input")
			return
		}
		monitor := store.Monitor{UserID: userID, URL: request.URL, IntervalSeconds: request.IntervalSeconds}
		if err := repo.CreateMonitor(r.Context(), &monitor); err != nil {
			log.Printf("create monitor: %v", err)
			httpresponse.Error(w, http.StatusInternalServerError, "internal server error")
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(monitor)
	}
}

func listMonitors(service authService, repo monitorStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := monitorUser(w, r, service)
		if !ok {
			return
		}
		monitors, err := repo.ListMonitors(r.Context(), userID)
		if err != nil {
			log.Printf("list monitors: %v", err)
			httpresponse.Error(w, http.StatusInternalServerError, "internal server error")
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(monitors)
	}
}
