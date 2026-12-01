package login

import (
	"context"
	"net/http"

	"apptime/backend/internal/auth"
	"apptime/backend/internal/httpresponse"
)

type Service interface {
	Login(context.Context, string, string) (auth.Tokens, error)
}

// New returns a handler that authenticates credentials from a JSON request.
func New(service Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Email    string `json:"email"`
			Password string `json:"password"`
		}
		if !httpresponse.Decode(w, r, &request) {
			return
		}
		tokens, err := service.Login(r.Context(), request.Email, request.Password)
		httpresponse.Tokens(w, tokens, err, http.StatusOK)
	}
}
