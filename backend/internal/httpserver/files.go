package httpserver

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"apptime/backend/internal/auth"
	"apptime/backend/internal/httpresponse"
)

const maxFileSize = 25 << 20

var fileIDPattern = regexp.MustCompile(`^[a-f0-9]{32}$`)

type uploadedFile struct {
	URL  string `json:"url"`
	Name string `json:"name"`
	Size int64  `json:"size"`
}

func fileUser(w http.ResponseWriter, r *http.Request, service authService) (int64, string, bool) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		httpresponse.Error(w, http.StatusUnauthorized, "unauthorized")
		return 0, "", false
	}
	id, err := service.VerifyAccess(token)
	if err == nil {
		_, err = service.Profile(r.Context(), token)
	}
	if err != nil {
		if errors.Is(err, auth.ErrUnauthorized) {
			httpresponse.Error(w, http.StatusUnauthorized, "unauthorized")
		} else {
			log.Printf("file authentication: %v", err)
			httpresponse.Error(w, http.StatusInternalServerError, "internal server error")
		}
		return 0, "", false
	}
	return id, token, true
}

// @Summary Upload a file
// @Description Upload one file up to 25 MiB.
// @Tags files
// @Accept multipart/form-data
// @Produce json
// @Security BearerAuth
// @Param file formData file true "File"
// @Success 201 {object} uploadedFile
// @Failure 400,401,403,413,500 {object} httpresponse.ErrorResponse
// @Router /files [post]
func uploadFile(service authService, dir string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		owner, _, ok := fileUser(w, r, service)
		if !ok {
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxFileSize+(64<<10))
		err := r.ParseMultipartForm(1 << 20)
		if r.MultipartForm != nil {
			defer r.MultipartForm.RemoveAll()
		}
		if err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				httpresponse.Error(w, http.StatusRequestEntityTooLarge, "file too large")
			} else {
				httpresponse.Error(w, http.StatusBadRequest, "invalid multipart form")
			}
			return
		}
		if len(r.MultipartForm.File) != 1 || len(r.MultipartForm.File["file"]) != 1 {
			httpresponse.Error(w, http.StatusBadRequest, "one file is required")
			return
		}
		input, header, err := r.FormFile("file")
		if err != nil {
			httpresponse.Error(w, http.StatusBadRequest, "invalid file")
			return
		}
		defer input.Close()
		name := path.Base(strings.ReplaceAll(header.Filename, `\`, "/"))
		if name == "." || name == ".." || name == "/" || name == "" || len(name) > 255 || !utf8.ValidString(name) || strings.IndexFunc(name, unicode.IsControl) >= 0 {
			httpresponse.Error(w, http.StatusBadRequest, "invalid filename")
			return
		}
		var random [16]byte
		if _, err = rand.Read(random[:]); err != nil {
			httpresponse.Error(w, http.StatusInternalServerError, "internal server error")
			return
		}
		id := hex.EncodeToString(random[:])
		ownerDir := filepath.Join(dir, strconv.FormatInt(owner, 10))
		if err = os.MkdirAll(ownerDir, 0700); err != nil {
			log.Printf("file directory: %v", err)
			httpresponse.Error(w, http.StatusInternalServerError, "internal server error")
			return
		}
		filePath := filepath.Join(ownerDir, id)
		output, err := os.OpenFile(filePath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			log.Printf("file create: %v", err)
			httpresponse.Error(w, http.StatusInternalServerError, "internal server error")
			return
		}
		size, err := io.Copy(output, io.LimitReader(input, maxFileSize+1))
		closeErr := output.Close()
		if err == nil {
			err = closeErr
		}
		if err != nil || size > maxFileSize {
			_ = os.Remove(filePath)
			if size > maxFileSize {
				httpresponse.Error(w, http.StatusRequestEntityTooLarge, "file too large")
			} else {
				log.Printf("file write: %v", err)
				httpresponse.Error(w, http.StatusInternalServerError, "internal server error")
			}
			return
		}
		result := uploadedFile{URL: "/files/" + strconv.FormatInt(owner, 10) + "/" + id, Name: name, Size: size}
		metadata, err := json.Marshal(result)
		if err == nil {
			err = os.WriteFile(filePath+".json", metadata, 0600)
		}
		if err != nil {
			_ = os.Remove(filePath)
			_ = os.Remove(filePath + ".json")
			log.Printf("file metadata: %v", err)
			httpresponse.Error(w, http.StatusInternalServerError, "internal server error")
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(result)
	}
}

func ownedFilePath(dir, fileURL string, owner int64) (string, bool) {
	parts := strings.Split(fileURL, "/")
	if len(parts) != 4 || parts[0] != "" || parts[1] != "files" || parts[2] != strconv.FormatInt(owner, 10) || !fileIDPattern.MatchString(parts[3]) {
		return "", false
	}
	return filepath.Join(dir, parts[2], parts[3]), true
}

// @Summary Download an owned file
// @Tags files
// @Produce application/octet-stream,json,plain
// @Security BearerAuth
// @Param owner path int true "Owner ID"
// @Param id path string true "File ID"
// @Success 200 {file} file
// @Header 200 {string} Content-Disposition "Attachment filename"
// @Failure 401,403,500 {object} httpresponse.ErrorResponse
// @Failure 404 {string} string "Not found"
// @Router /files/{owner}/{id} [get]
func downloadFile(service authService, dir string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		owner, _, ok := fileUser(w, r, service)
		if !ok {
			return
		}
		filePath, ok := ownedFilePath(dir, "/files/"+r.PathValue("owner")+"/"+r.PathValue("id"), owner)
		if !ok {
			http.NotFound(w, r)
			return
		}
		metadata, err := os.ReadFile(filePath + ".json")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		var info uploadedFile
		if err = json.Unmarshal(metadata, &info); err != nil {
			httpresponse.Error(w, http.StatusInternalServerError, "internal server error")
			return
		}
		file, err := os.Open(filePath)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer file.Close()
		stat, err := file.Stat()
		if err != nil || !stat.Mode().IsRegular() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": info.Name}))
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		http.ServeContent(w, r, info.Name, stat.ModTime(), file)
	}
}
