package httpresponse

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"

	"apptime/backend/internal/auth"
	"apptime/backend/internal/store"
)

// TokenResponse contains an access token and its lifetime in seconds.
type TokenResponse struct {
	AccessToken string `json:"access_token"`
	ExpiresIn   int    `json:"expires_in"`
}

// ErrorResponse contains an error message.
type ErrorResponse struct {
	Error string `json:"error"`
}

// Decode accepts one size-limited JSON value and writes an error response on failure.
func Decode(w http.ResponseWriter, r *http.Request, value any) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		Error(w, http.StatusUnsupportedMediaType, "expected application/json")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		Error(w, http.StatusBadRequest, "invalid JSON")
		return false
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		Error(w, http.StatusBadRequest, "invalid JSON")
		return false
	}
	return true
}

// Tokens writes an authentication error or an access token and refresh cookie.
func Tokens(w http.ResponseWriter, tokens auth.Tokens, err error, success int) {
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrInvalidInput):
			Error(w, http.StatusBadRequest, "invalid input")
		case errors.Is(err, auth.ErrUnauthorized):
			Error(w, http.StatusUnauthorized, "invalid credentials or refresh token")
		case errors.Is(err, store.ErrDuplicateEmail):
			Error(w, http.StatusConflict, "email already registered")
		default:
			log.Printf("authentication error: %v", err)
			Error(w, http.StatusInternalServerError, "internal server error")
		}
		return
	}
	http.SetCookie(w, &http.Cookie{Name: "refresh_token", Value: tokens.Refresh, Path: "/auth/refresh", MaxAge: int(auth.RefreshTTL.Seconds()), HttpOnly: true, Secure: true, SameSite: http.SameSiteNoneMode})
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, success, TokenResponse{AccessToken: tokens.Access, ExpiresIn: int(auth.AccessTTL.Seconds())})
}

// Error writes a JSON error message with the given HTTP status.
func Error(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, ErrorResponse{Error: message})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
