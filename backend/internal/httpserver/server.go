package httpserver

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"path/filepath"
	"strings"

	"apptime/backend/internal/auth"
	"apptime/backend/internal/controllers/login"
	"apptime/backend/internal/controllers/refresh"
	"apptime/backend/internal/controllers/register"
	"apptime/backend/internal/httpresponse"
)

type authService interface {
	register.Service
	login.Service
	refresh.Service
	Profile(context.Context, string) (auth.Profile, error)
	UpdateProfile(context.Context, string, string) (auth.Profile, error)
	UpdateProfileAvatar(context.Context, string, string, string) (auth.Profile, error)
	VerifyAccess(string) (int64, error)
	Logout(context.Context, string) error
}

// New creates an API handler using the default storage directories.
func New(service authService, origin string) http.Handler {
	return NewWithStorageDirs(service, origin, "uploads/avatars", "uploads/files")
}

// NewWithAvatarDir creates an API handler with file storage beneath the avatar directory.
func NewWithAvatarDir(service authService, origin, avatarDir string) http.Handler {
	return NewWithStorageDirs(service, origin, avatarDir, filepath.Join(avatarDir, "files"))
}

// NewWithStorageDirs creates an API handler; monitor routes require a monitor store.
func NewWithStorageDirs(service authService, origin, avatarDir, fileDir string, monitors ...monitorStore) http.Handler {
	mux := http.NewServeMux()
	if len(monitors) > 0 {
		mux.HandleFunc("POST /monitors", createMonitor(service, monitors[0]))
		mux.HandleFunc("POST /monitors/list", listMonitors(service, monitors[0]))
		mux.HandleFunc("POST /monitors/history", monitorHistory(service, monitors[0]))
		mux.HandleFunc("POST /monitors/favicon", monitorFavicon(service))
		mux.HandleFunc("POST /monitors/{id}/update", updateMonitor(service, monitors[0]))
		mux.HandleFunc("POST /monitors/{id}/delete", deleteMonitor(service, monitors[0]))
	}
	mux.HandleFunc("POST /files", uploadFile(service, fileDir))
	mux.HandleFunc("GET /files/{owner}/{id}", downloadFile(service, fileDir))
	mux.HandleFunc("POST /auth/profile/avatar/from-file", avatarFromFile(service, fileDir, avatarDir))
	mux.HandleFunc("POST /auth/profile/avatar", uploadAvatar(service, avatarDir))
	mux.HandleFunc("GET /avatars/{filename}", serveAvatar(avatarDir))
	mux.HandleFunc("POST /auth/register", register.New(service))
	mux.HandleFunc("POST /auth/login", login.New(service))
	mux.HandleFunc("POST /auth/refresh", refresh.New(service, origin))
	mux.HandleFunc("POST /auth/profile", profile(service))
	mux.HandleFunc("POST /auth/profile/update", updateProfile(service))
	mux.HandleFunc("POST /auth/refresh/logout", logout(service, origin))
	return cors(mux, origin)
}

type profileUpdateRequest struct {
	Name string `json:"name" binding:"required"`
}

// @Summary Get the current profile
// @Tags profile
// @Produce json
// @Security BearerAuth
// @Success 200 {object} auth.Profile
// @Failure 401,403,500 {object} httpresponse.ErrorResponse
// @Router /auth/profile [post]
func profile(service authService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			httpresponse.Error(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		profile, err := service.Profile(r.Context(), token)
		if errors.Is(err, auth.ErrUnauthorized) {
			httpresponse.Error(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		if err != nil {
			log.Printf("profile error: %v", err)
			httpresponse.Error(w, http.StatusInternalServerError, "internal server error")
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(profile)
	}
}

// @Summary Update the profile name
// @Tags profile
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body profileUpdateRequest true "Name (up to 100 characters)"
// @Success 200 {object} auth.Profile
// @Failure 400,401,403,415,500 {object} httpresponse.ErrorResponse
// @Router /auth/profile/update [post]
func updateProfile(service authService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			httpresponse.Error(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		var request profileUpdateRequest
		if !httpresponse.Decode(w, r, &request) {
			return
		}
		profile, err := service.UpdateProfile(r.Context(), token, request.Name)
		switch {
		case errors.Is(err, auth.ErrUnauthorized):
			httpresponse.Error(w, http.StatusUnauthorized, "unauthorized")
		case errors.Is(err, auth.ErrInvalidInput):
			httpresponse.Error(w, http.StatusBadRequest, "invalid input")
		case err != nil:
			log.Printf("update profile error: %v", err)
			httpresponse.Error(w, http.StatusInternalServerError, "internal server error")
		default:
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			_ = json.NewEncoder(w).Encode(profile)
		}
	}
}

// @Summary Log out the refresh session
// @Description Revokes the refresh session when a cookie is present and clears the cookie.
// @Tags auth
// @Produce json
// @Param Origin header string true "Configured frontend origin"
// @Param Cookie header string false "refresh_token cookie"
// @Success 204
// @Header 204 {string} Set-Cookie "Cleared refresh token cookie"
// @Failure 403,500 {object} httpresponse.ErrorResponse
// @Router /auth/refresh/logout [post]
func logout(service authService, origin string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Origin") != origin {
			httpresponse.Error(w, http.StatusForbidden, "origin not allowed")
			return
		}
		token := ""
		if cookie, err := r.Cookie("refresh_token"); err == nil {
			token = cookie.Value
		}
		if err := service.Logout(r.Context(), token); err != nil {
			log.Printf("logout error: %v", err)
			httpresponse.Error(w, http.StatusInternalServerError, "internal server error")
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "refresh_token", Path: "/auth/refresh", MaxAge: -1, HttpOnly: true, Secure: true, SameSite: http.SameSiteNoneMode})
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
	}
}

func cors(next http.Handler, allowedOrigin string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Vary", "Origin")
		origin := r.Header.Get("Origin")
		if origin != "" && origin != allowedOrigin {
			httpresponse.Error(w, http.StatusForbidden, "origin not allowed")
			return
		}
		if origin != "" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
		}
		if r.Method == http.MethodOptions {
			w.Header().Add("Vary", "Access-Control-Request-Method")
			w.Header().Add("Vary", "Access-Control-Request-Headers")
			method := r.Header.Get("Access-Control-Request-Method")
			if origin == "" || (method != http.MethodPost && !(method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/files/"))) {
				httpresponse.Error(w, http.StatusForbidden, "preflight not allowed")
				return
			}
			w.Header().Set("Access-Control-Allow-Methods", method)
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
