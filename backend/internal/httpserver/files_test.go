package httpserver

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fileRequest(t *testing.T, token, name string, data []byte) *http.Request {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("file", name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/files", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	return req
}

func TestFilesAndAvatarFromFile(t *testing.T) {
	root := t.TempDir()
	handler := NewWithStorageDirs(&fakeAuth{}, "http://localhost:3000", filepath.Join(root, "avatars"), filepath.Join(root, "files"))
	var imageData bytes.Buffer
	if err := png.Encode(&imageData, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	var imageURL, textURL string
	for _, tc := range []struct {
		name string
		data []byte
	}{
		{"document.pdf", []byte("%PDF-1.7\nexample")},
		{"документ.pdf", []byte("pdf")},
		{"notes.txt", []byte("text file")},
		{"empty.bin", nil},
		{"picture.png", imageData.Bytes()},
		{"script.svg", []byte("<svg onload='alert(1)'/>")},
	} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, fileRequest(t, "jwt", tc.name, tc.data))
		var saved uploadedFile
		if err := json.Unmarshal(w.Body.Bytes(), &saved); w.Code != http.StatusCreated || err != nil || saved.Name != tc.name || saved.Size != int64(len(tc.data)) {
			t.Fatalf("upload %s: %d %+v %v", tc.name, w.Code, saved, err)
		}
		if tc.name == "picture.png" {
			imageURL = saved.URL
		}
		if tc.name == "notes.txt" {
			textURL = saved.URL
		}
		get := httptest.NewRequest("GET", saved.URL, nil)
		get.Header.Set("Authorization", "Bearer jwt")
		download := httptest.NewRecorder()
		handler.ServeHTTP(download, get)
		_, params, err := mime.ParseMediaType(download.Header().Get("Content-Disposition"))
		if download.Code != http.StatusOK || !bytes.Equal(download.Body.Bytes(), tc.data) || download.Header().Get("Content-Type") != "application/octet-stream" || params["filename"] != tc.name || err != nil {
			t.Fatalf("download %s: %d %v", tc.name, download.Code, err)
		}
		for _, token := range []string{"", "other"} {
			get := httptest.NewRequest("GET", saved.URL, nil)
			if token != "" {
				get.Header.Set("Authorization", "Bearer "+token)
			}
			blocked := httptest.NewRecorder()
			handler.ServeHTTP(blocked, get)
			if token == "" && blocked.Code != 401 || token != "" && blocked.Code != 404 {
				t.Fatalf("download by %q: %d", token, blocked.Code)
			}
		}
	}
	apply := func(token, fileURL string) *httptest.ResponseRecorder {
		payload, err := json.Marshal(map[string]string{"name": "Alice", "file_url": fileURL})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("POST", "/auth/profile/avatar/from-file", bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w
	}
	for _, tc := range []struct {
		token, url string
		status     int
	}{
		{"jwt", imageURL, 200}, {"other", imageURL, 400}, {"bad", imageURL, 401}, {"jwt", textURL, 400}, {"jwt", "/files/1/../../secret", 400},
	} {
		w := apply(tc.token, tc.url)
		if w.Code != tc.status {
			t.Fatalf("avatar from %s: %d %s", tc.url, w.Code, w.Body.String())
		}
	}
	unauthorized := httptest.NewRecorder()
	handler.ServeHTTP(unauthorized, fileRequest(t, "bad", "a.txt", []byte("test")))
	if unauthorized.Code != 401 {
		t.Fatalf("unauthorized upload: %d", unauthorized.Code)
	}
	oversize := httptest.NewRecorder()
	handler.ServeHTTP(oversize, fileRequest(t, "jwt", "big.bin", bytes.Repeat([]byte("x"), maxFileSize+1)))
	if oversize.Code != 413 {
		t.Fatalf("large upload: %d", oversize.Code)
	}
	entries, err := os.ReadDir(filepath.Join(root, "files", "1"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 12 {
		t.Fatalf("invalid upload left files: %d", len(entries))
	}
	preflight := httptest.NewRequest("OPTIONS", imageURL, nil)
	preflight.Header.Set("Origin", "http://localhost:3000")
	preflight.Header.Set("Access-Control-Request-Method", "GET")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, preflight)
	if w.Code != 204 || !strings.Contains(w.Header().Get("Access-Control-Allow-Methods"), "GET") {
		t.Fatalf("download preflight: %d", w.Code)
	}
}
