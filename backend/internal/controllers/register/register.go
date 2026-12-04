package register

import (
	"context"
	"net/http"

	"apptime/backend/internal/auth"
	"apptime/backend/internal/httpresponse"
)

// Request contains the credentials for register.
type Request struct {
	Email    string `json:"email" binding:"required"`
	Name     string `json:"name" binding:"required"`
	Password string `json:"password" binding:"required"`
}

type Service interface {
	Register(context.Context, string, string, string) (auth.Tokens, error)
}

// New returns a handler that registers an account from a JSON request.
// @Summary Register an account
// @Tags auth
// @Accept json
// @Produce json
// @Param request body register.Request true "Email, name and password"
// @Success 201 {object} httpresponse.TokenResponse
// @Header 201 {string} Set-Cookie "Refresh token cookie"
// @Failure 400,403,409,415,500 {object} httpresponse.ErrorResponse
// @Router /auth/register [post]
func New(service Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request Request
		if !httpresponse.Decode(w, r, &request) {
			return
		}
		tokens, err := service.Register(r.Context(), request.Email, request.Name, request.Password)
		httpresponse.Tokens(w, tokens, err, http.StatusCreated)
	}
}
