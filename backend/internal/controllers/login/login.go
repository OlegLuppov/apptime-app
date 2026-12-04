package login

import (
	"context"
	"net/http"

	"apptime/backend/internal/auth"
	"apptime/backend/internal/httpresponse"
)

// Request contains the credentials for login.
type Request struct {
	Email    string `json:"email" binding:"required"`
	Password string `json:"password" binding:"required"`
}

type Service interface {
	Login(context.Context, string, string) (auth.Tokens, error)
}

// New returns a handler that authenticates credentials from a JSON request.
// @Summary Log in
// @Tags auth
// @Accept json
// @Produce json
// @Param request body login.Request true "Email and password"
// @Success 200 {object} httpresponse.TokenResponse
// @Header 200 {string} Set-Cookie "Refresh token cookie"
// @Failure 400,401,403,415,500 {object} httpresponse.ErrorResponse
// @Router /auth/login [post]
func New(service Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request Request
		if !httpresponse.Decode(w, r, &request) {
			return
		}
		tokens, err := service.Login(r.Context(), request.Email, request.Password)
		httpresponse.Tokens(w, tokens, err, http.StatusOK)
	}
}
