package httpserver

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestAvatarSizeLimit(t *testing.T) {
	const limit = 5 << 20
	root := t.TempDir()
	handler := NewWithStorageDirs(&fakeAuth{}, "http://localhost:3000", filepath.Join(root, "avatars"), filepath.Join(root, "files"))
	var imageData bytes.Buffer
	if err := png.Encode(&imageData, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		size   int
		status int
	}{
		{"at limit", limit, http.StatusOK},
		{"over limit", limit + 1, http.StatusRequestEntityTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := make([]byte, tc.size)
			copy(data, imageData.Bytes())
			direct := httptest.NewRecorder()
			handler.ServeHTTP(direct, avatarRequest(t, "jwt", "Alice", data))
			if direct.Code != tc.status {
				t.Fatalf("direct upload: got %d, want %d: %s", direct.Code, tc.status, direct.Body.String())
			}
			uploaded := httptest.NewRecorder()
			handler.ServeHTTP(uploaded, fileRequest(t, "jwt", "avatar.png", data))
			var file uploadedFile
			if err := json.Unmarshal(uploaded.Body.Bytes(), &file); uploaded.Code != http.StatusCreated || err != nil {
				t.Fatalf("file upload: %d, %v", uploaded.Code, err)
			}
			payload, err := json.Marshal(map[string]string{"name": "Alice", "file_url": file.URL})
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest("POST", "/auth/profile/avatar/from-file", bytes.NewReader(payload))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer jwt")
			fromFile := httptest.NewRecorder()
			handler.ServeHTTP(fromFile, req)
			if fromFile.Code != tc.status {
				t.Fatalf("avatar from file: got %d, want %d: %s", fromFile.Code, tc.status, fromFile.Body.String())
			}
		})
	}
}
