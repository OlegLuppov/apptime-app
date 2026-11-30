package httpserver

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"apptime/backend/internal/auth"
)

func avatarRequest(t *testing.T, token, name string, data []byte) *http.Request {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	if err := form.WriteField("name", name); err != nil {
		t.Fatal(err)
	}
	file, err := form.CreateFormFile("avatar", "picture.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/auth/profile/avatar", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	return req
}

func TestAvatarUploadAndServe(t *testing.T) {
	dir := t.TempDir()
	handler := NewWithAvatarDir(&fakeAuth{}, "http://localhost:3000", dir)
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{255, 0, 0, 255})
	for _, format := range []string{"png", "jpeg"} {
		var data bytes.Buffer
		if format == "png" {
			if err := png.Encode(&data, img); err != nil {
				t.Fatal(err)
			}
		} else {
			if err := jpeg.Encode(&data, img, nil); err != nil {
				t.Fatal(err)
			}
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, avatarRequest(t, "jwt", "Alice", data.Bytes()))
		if w.Code != http.StatusOK {
			t.Fatalf("%s upload: %d %s", format, w.Code, w.Body.String())
		}
		var profile auth.Profile
		if err := json.Unmarshal(w.Body.Bytes(), &profile); err != nil || profile.AvatarURL == "" {
			t.Fatalf("profile: %+v %v", profile, err)
		}
		served := httptest.NewRecorder()
		handler.ServeHTTP(served, httptest.NewRequest("GET", profile.AvatarURL, nil))
		if served.Code != http.StatusOK {
			t.Fatalf("serve avatar: %d", served.Code)
		}
		if _, gotFormat, err := image.Decode(bytes.NewReader(served.Body.Bytes())); err != nil || gotFormat != format {
			t.Fatalf("served image: %s %v", gotFormat, err)
		}
	}
	before, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		token, name string
		data        []byte
		status      int
	}{
		{"bad", "Alice", []byte("bad"), 401}, {"jwt", "Alice", []byte("not an image"), 400}, {"jwt", "Alice", bytes.Repeat([]byte("x"), maxAvatarSize+1), 413},
	} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, avatarRequest(t, tc.token, tc.name, tc.data))
		if w.Code != tc.status {
			t.Fatalf("expected %d, got %d: %s", tc.status, w.Code, w.Body.String())
		}
	}
	after, err := os.ReadDir(dir)
	if err != nil || len(before) != len(after) {
		t.Fatalf("failed upload left files: %v", err)
	}
	var validImage bytes.Buffer
	if err := png.Encode(&validImage, img); err != nil {
		t.Fatal(err)
	}
	invalidName := httptest.NewRecorder()
	handler.ServeHTTP(invalidName, avatarRequest(t, "jwt", " ", validImage.Bytes()))
	if invalidName.Code != http.StatusBadRequest {
		t.Fatalf("invalid name: %d", invalidName.Code)
	}
	after, err = os.ReadDir(dir)
	if err != nil || len(before) != len(after) {
		t.Fatalf("failed profile update left files: %v", err)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest("GET", "/avatars/not-an-image", nil))
	if w.Code != 404 {
		t.Fatalf("invalid filename: %d", w.Code)
	}
}
