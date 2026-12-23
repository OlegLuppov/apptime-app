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
	UpdateMonitor(context.Context, int64, int64, string, int) (store.Monitor, error)
	DeleteMonitor(context.Context, int64, int64) error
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

type createMonitorRequest struct {
	URL             string `json:"url" binding:"required"`
	IntervalSeconds int    `json:"interval_seconds" binding:"required"`
}

func (request *createMonitorRequest) valid() bool {
	request.URL = strings.TrimSpace(request.URL)
	u, err := url.Parse(request.URL)
	return err == nil && len(request.URL) <= 2048 && u.Hostname() != "" &&
		(u.Scheme == "http" || u.Scheme == "https") && u.User == nil &&
		request.IntervalSeconds >= 1 && request.IntervalSeconds <= 2147483647
}

// @Summary Create a monitor
// @Description HTTP(S) URL up to 2048 bytes; interval from 1 to 2147483647 seconds. Limit: 100 monitors per user and 10 creations per minute.
// @Tags monitors
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body createMonitorRequest true "Monitor settings"
// @Success 201 {object} store.Monitor
// @Failure 400,401,403,409,415,429,500 {object} httpresponse.ErrorResponse
// @Header 429 {string} Retry-After "Seconds until retry"
// @Router /monitors [post]
func createMonitor(service authService, repo monitorStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := monitorUser(w, r, service)
		if !ok {
			return
		}
		if !allowMonitorRequest(w, r, repo, userID) {
			return
		}
		var request createMonitorRequest
		if !httpresponse.Decode(w, r, &request) {
			return
		}
		if !request.valid() {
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

// @Summary List monitors
// @Description Returns up to 25 monitors in descending ID order. Monitor CRUD endpoints share a limit of 120 requests per user per minute.
// @Tags monitors
// @Produce json
// @Security BearerAuth
// @Param before query int false "Return monitors with IDs below this positive cursor"
// @Success 200 {array} store.Monitor
// @Failure 400,401,403,429,500 {object} httpresponse.ErrorResponse
// @Header 429 {string} Retry-After "Seconds until retry"
// @Router /monitors/list [post]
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

func monitorID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		httpresponse.Error(w, http.StatusBadRequest, "invalid monitor id")
		return 0, false
	}
	return id, true
}

// @Summary Update a monitor
// @Description Replace the URL and interval using the same validation as creation.
// @Tags monitors
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path int true "Monitor ID"
// @Param request body createMonitorRequest true "Monitor settings"
// @Success 200 {object} store.Monitor
// @Failure 400,401,403,404,415,429,500 {object} httpresponse.ErrorResponse
// @Header 429 {string} Retry-After "Seconds until retry"
// @Router /monitors/{id}/update [post]
func updateMonitor(service authService, repo monitorStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := monitorUser(w, r, service)
		if !ok || !allowMonitorRequest(w, r, repo, userID) {
			return
		}
		id, ok := monitorID(w, r)
		if !ok {
			return
		}
		var request createMonitorRequest
		if !httpresponse.Decode(w, r, &request) {
			return
		}
		if !request.valid() {
			httpresponse.Error(w, http.StatusBadRequest, "invalid input")
			return
		}
		monitor, err := repo.UpdateMonitor(r.Context(), userID, id, request.URL, request.IntervalSeconds)
		if errors.Is(err, store.ErrNotFound) {
			httpresponse.Error(w, http.StatusNotFound, "monitor not found")
			return
		}
		if err != nil {
			log.Printf("update monitor: %v", err)
			httpresponse.Error(w, http.StatusInternalServerError, "internal server error")
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(monitor)
	}
}

// @Summary Delete a monitor
// @Tags monitors
// @Produce json
// @Security BearerAuth
// @Param id path int true "Monitor ID"
// @Success 204
// @Failure 400,401,403,404,429,500 {object} httpresponse.ErrorResponse
// @Header 429 {string} Retry-After "Seconds until retry"
// @Router /monitors/{id}/delete [post]
func deleteMonitor(service authService, repo monitorStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := monitorUser(w, r, service)
		if !ok || !allowMonitorRequest(w, r, repo, userID) {
			return
		}
		id, ok := monitorID(w, r)
		if !ok {
			return
		}
		err := repo.DeleteMonitor(r.Context(), userID, id)
		if errors.Is(err, store.ErrNotFound) {
			httpresponse.Error(w, http.StatusNotFound, "monitor not found")
			return
		}
		if err != nil {
			log.Printf("delete monitor: %v", err)
			httpresponse.Error(w, http.StatusInternalServerError, "internal server error")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
