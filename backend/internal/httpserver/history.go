package httpserver

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"apptime/backend/internal/httpresponse"
	"apptime/backend/internal/store"
)

type historyStore interface {
	MonitorHistory(context.Context, int64, []int64, string) (store.HistoryResponse, error)
}

type historyRequest struct {
	MonitorIDs []int64 `json:"monitor_ids"`
	Period     string  `json:"period" enums:"24h,7d,30d"`
}

func (request historyRequest) valid() bool {
	if len(request.MonitorIDs) == 0 || len(request.MonitorIDs) > store.MonitorPageSize {
		return false
	}
	if request.Period != "24h" && request.Period != "7d" && request.Period != "30d" {
		return false
	}
	seen := map[int64]bool{}
	for _, id := range request.MonitorIDs {
		if id <= 0 || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

// @Summary Get monitor history
// @Description Batch of 1-25 unique owned monitor IDs. Period 24h uses 5-minute steps, 7d hourly, 30d 3-hourly. Empty buckets have null percentages. Shares the 120 requests/minute monitor limit.
// @Tags monitors
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body historyRequest true "Monitor IDs and period"
// @Success 200 {object} store.HistoryResponse
// @Failure 400,401,403,404,415,429,500 {object} httpresponse.ErrorResponse
// @Header 429 {string} Retry-After "Seconds until retry"
// @Router /monitors/history [post]
func monitorHistory(service authService, repo monitorStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := monitorUser(w, r, service)
		if !ok || !allowMonitorRequest(w, r, repo, userID) {
			return
		}
		var request historyRequest
		if !httpresponse.Decode(w, r, &request) {
			return
		}
		if !request.valid() {
			httpresponse.Error(w, http.StatusBadRequest, "invalid input")
			return
		}
		history, ok := repo.(historyStore)
		if !ok {
			httpresponse.Error(w, http.StatusInternalServerError, "history unavailable")
			return
		}
		response, err := history.MonitorHistory(r.Context(), userID, request.MonitorIDs, request.Period)
		if errors.Is(err, store.ErrNotFound) {
			httpresponse.Error(w, http.StatusNotFound, "monitor not found")
			return
		}
		if err != nil {
			log.Printf("monitor history: %v", err)
			httpresponse.Error(w, http.StatusInternalServerError, "internal server error")
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(response)
	}
}
