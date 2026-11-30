package httpserver

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"apptime/backend/internal/httpresponse"
	"apptime/backend/internal/store"
)

type monitorStore interface {
	AllowMonitorRequest(context.Context, int64) (bool, error)
	CreateMonitor(context.Context, *store.Monitor) error
	ListMonitors(context.Context, int64, int64) ([]store.Monitor, error)
}

func allowMonitorRequest(w http.ResponseWriter, r *http.Request, repo monitorStore, userID int64) bool {
	allowed, err := repo.AllowMonitorRequest(r.Context(), userID)
	if err != nil {
		log.Printf("monitor rate limit: %v", err)
		httpresponse.Error(w, http.StatusInternalServerError, "internal server error")
		return false
	}
	if !allowed {
		w.Header().Set("Retry-After", "60")
		httpresponse.Error(w, http.StatusTooManyRequests, "monitor request rate exceeded")
		return false
	}
	return true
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
		if !allowMonitorRequest(w, r, repo, userID) {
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
			if errors.Is(err, store.ErrMonitorQuota) {
				httpresponse.Error(w, http.StatusConflict, "monitor quota reached")
				return
			}
			if errors.Is(err, store.ErrMonitorRate) {
				w.Header().Set("Retry-After", "60")
				httpresponse.Error(w, http.StatusTooManyRequests, "monitor creation rate exceeded")
				return
			}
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
		if !allowMonitorRequest(w, r, repo, userID) {
			return
		}
		var before int64
		if raw := r.URL.Query().Get("before"); raw != "" {
			var err error
			before, err = strconv.ParseInt(raw, 10, 64)
			if err != nil || before <= 0 {
				httpresponse.Error(w, http.StatusBadRequest, "invalid cursor")
				return
			}
		}
		monitors, err := repo.ListMonitors(r.Context(), userID, before)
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
