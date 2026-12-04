package httpserver

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"apptime/backend/internal/auth"
	"apptime/backend/internal/httpresponse"
)

const maxAvatarSize = 5 << 20

var avatarFilename = regexp.MustCompile(`^[a-f0-9]{32}\.(png|jpg)$`)

// @Summary Upload a profile avatar
// @Description PNG or JPEG up to 5 MiB and 4096 by 4096 pixels.
// @Tags profile
// @Accept multipart/form-data
// @Produce json
// @Security BearerAuth
// @Param name formData string true "Profile name"
// @Param avatar formData file true "Avatar image"
// @Success 200 {object} auth.Profile
// @Failure 400,401,403,413,500 {object} httpresponse.ErrorResponse
// @Router /auth/profile/avatar [post]
func uploadAvatar(service authService, dir string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			httpresponse.Error(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		if _, err := service.Profile(r.Context(), token); err != nil {
			if errors.Is(err, auth.ErrUnauthorized) {
				httpresponse.Error(w, http.StatusUnauthorized, "unauthorized")
			} else {
				log.Printf("avatar authentication: %v", err)
				httpresponse.Error(w, http.StatusInternalServerError, "internal server error")
			}
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxAvatarSize+64<<10)
		if err := r.ParseMultipartForm(maxAvatarSize + 64<<10); err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				httpresponse.Error(w, http.StatusRequestEntityTooLarge, "image too large")
			} else {
				httpresponse.Error(w, http.StatusBadRequest, "invalid multipart form")
			}
			return
		}
		defer r.MultipartForm.RemoveAll()
		if len(r.MultipartForm.File["avatar"]) != 1 || len(r.MultipartForm.Value["name"]) != 1 {
			httpresponse.Error(w, http.StatusBadRequest, "invalid input")
			return
		}
		file, _, err := r.FormFile("avatar")
		if err != nil {
			httpresponse.Error(w, http.StatusBadRequest, "invalid image")
			return
		}
		defer file.Close()
		data, err := io.ReadAll(io.LimitReader(file, maxAvatarSize+1))
		if err != nil {
			httpresponse.Error(w, http.StatusBadRequest, "invalid image")
			return
		}
		if len(data) > maxAvatarSize {
			httpresponse.Error(w, http.StatusRequestEntityTooLarge, "image too large")
			return
		}
		saveAvatar(w, r, service, dir, token, r.MultipartForm.Value["name"][0], data)
	}
}

type avatarFromFileRequest struct {
	Name    string `json:"name" binding:"required"`
	FileURL string `json:"file_url" binding:"required"`
}

// @Summary Set an avatar from an uploaded file
// @Description The file must belong to the user and contain a PNG or JPEG up to 5 MiB and 4096 by 4096 pixels.
// @Tags profile
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body avatarFromFileRequest true "Profile name and file URL"
// @Success 200 {object} auth.Profile
// @Failure 400,401,403,413,415,500 {object} httpresponse.ErrorResponse
// @Router /auth/profile/avatar/from-file [post]
func avatarFromFile(service authService, fileDir, avatarDir string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		owner, token, ok := fileUser(w, r, service)
		if !ok {
			return
		}
		var request avatarFromFileRequest
		if !httpresponse.Decode(w, r, &request) {
			return
		}
		filePath, ok := ownedFilePath(fileDir, request.FileURL, owner)
		if !ok {
			httpresponse.Error(w, http.StatusBadRequest, "invalid file")
			return
		}
		if _, err := os.Stat(filePath + ".json"); err != nil {
			httpresponse.Error(w, http.StatusBadRequest, "invalid file")
			return
		}
		file, err := os.Open(filePath)
		if err != nil {
			httpresponse.Error(w, http.StatusBadRequest, "invalid file")
			return
		}
		defer file.Close()
		data, err := io.ReadAll(io.LimitReader(file, maxAvatarSize+1))
		if err != nil {
			log.Printf("avatar file read: %v", err)
			httpresponse.Error(w, http.StatusInternalServerError, "internal server error")
			return
		}
		if len(data) > maxAvatarSize {
			httpresponse.Error(w, http.StatusRequestEntityTooLarge, "image too large")
			return
		}
		saveAvatar(w, r, service, avatarDir, token, request.Name, data)
	}
}

func saveAvatar(w http.ResponseWriter, r *http.Request, service authService, dir, token, name string, data []byte) {
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "png" && format != "jpeg") || config.Width < 1 || config.Height < 1 || config.Width > 4096 || config.Height > 4096 {
		httpresponse.Error(w, http.StatusBadRequest, "invalid image")
		return
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		httpresponse.Error(w, http.StatusBadRequest, "invalid image")
		return
	}
	var random [16]byte
	if _, err = rand.Read(random[:]); err != nil {
		httpresponse.Error(w, http.StatusInternalServerError, "internal server error")
		return
	}
	ext := ".png"
	if format == "jpeg" {
		ext = ".jpg"
	}
	filename := hex.EncodeToString(random[:]) + ext
	if err = os.MkdirAll(dir, 0755); err != nil {
		log.Printf("avatar directory: %v", err)
		httpresponse.Error(w, http.StatusInternalServerError, "internal server error")
		return
	}
	path := filepath.Join(dir, filename)
	output, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		log.Printf("avatar create: %v", err)
		httpresponse.Error(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if format == "png" {
		err = png.Encode(output, img)
	} else {
		err = jpeg.Encode(output, img, &jpeg.Options{Quality: 90})
	}
	closeErr := output.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(path)
		log.Printf("avatar write: %v", err)
		httpresponse.Error(w, http.StatusInternalServerError, "internal server error")
		return
	}
	profile, err := service.UpdateProfileAvatar(r.Context(), token, name, "/avatars/"+filename)
	if err != nil {
		_ = os.Remove(path)
		switch {
		case errors.Is(err, auth.ErrUnauthorized):
			httpresponse.Error(w, http.StatusUnauthorized, "unauthorized")
		case errors.Is(err, auth.ErrInvalidInput):
			httpresponse.Error(w, http.StatusBadRequest, "invalid input")
		default:
			log.Printf("avatar update: %v", err)
			httpresponse.Error(w, http.StatusInternalServerError, "internal server error")
		}
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(profile)
}

// @Summary Get an avatar image
// @Tags profile
// @Produce image/png,image/jpeg,json,plain
// @Param filename path string true "Avatar filename"
// @Success 200 {file} file
// @Failure 403 {object} httpresponse.ErrorResponse
// @Failure 404 {string} string "Not found"
// @Router /avatars/{filename} [get]
func serveAvatar(dir string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		filename := r.PathValue("filename")
		if !avatarFilename.MatchString(filename) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		http.ServeFile(w, r, filepath.Join(dir, filename))
	}
}
