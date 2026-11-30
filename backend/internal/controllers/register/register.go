package register

import (
	"context"
	"net/http"

	"apptime/backend/internal/auth"
	"apptime/backend/internal/httpresponse"
)

type Service interface {
	Register(context.Context, string, string, string) (auth.Tokens, error)
}

func New(service Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Email    string `json:"email"`
			Name     string `json:"name"`
			Password string `json:"password"`
		}
		if !httpresponse.Decode(w, r, &request) {
			return
		}
		tokens, err := service.Register(r.Context(), request.Email, request.Name, request.Password)
		httpresponse.Tokens(w, tokens, err, http.StatusCreated)
	}
}
