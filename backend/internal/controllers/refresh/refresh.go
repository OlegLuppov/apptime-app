package refresh

import (
	"context"
	"net/http"
	"strings"

	"apptime/backend/internal/auth"
	"apptime/backend/internal/httpresponse"
)

type Service interface {
	Refresh(context.Context, string) (auth.Tokens, error)
}

// New returns a handler that rotates the refresh cookie for the allowed origin.
// @Summary Rotate the refresh token
// @Tags auth
// @Produce json
// @Param Origin header string true "Configured frontend origin"
// @Param Cookie header string true "refresh_token cookie"
// @Success 200 {object} httpresponse.TokenResponse
// @Header 200 {string} Set-Cookie "Rotated refresh token cookie"
// @Failure 401,403,500 {object} httpresponse.ErrorResponse
// @Router /auth/refresh [post]
func New(service Service, origin string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Origin") != origin {
			httpresponse.Error(w, http.StatusForbidden, "origin not allowed")
			return
		}
		cookie, err := r.Cookie("refresh_token")
		if err != nil || strings.TrimSpace(cookie.Value) == "" {
			httpresponse.Error(w, http.StatusUnauthorized, "invalid credentials or refresh token")
			return
		}
		tokens, err := service.Refresh(r.Context(), cookie.Value)
		httpresponse.Tokens(w, tokens, err, http.StatusOK)
	}
}
