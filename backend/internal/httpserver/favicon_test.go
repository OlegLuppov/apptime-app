package httpserver

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"apptime/backend/internal/store"
)

func TestFindFavicon(t *testing.T) {
	var pngBytes bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.Set(0, 0, color.White)
	if err := png.Encode(&pngBytes, img); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/page":
			_, _ = w.Write([]byte(`<link rel="shortcut icon" href="/wrong"><link rel="icon" href="/assets/icon.png">`))
		case "/large":
			_, _ = w.Write([]byte(`<link rel="apple-touch-icon" href="/assets/icon.png">` + strings.Repeat(" ", 1024*1024)))
		case "/assets/icon.png", "/favicon.png":
			_, _ = w.Write(pngBytes.Bytes())
		case "/missing":
			_, _ = w.Write([]byte(`<link rel="icon" href="/wrong">`))
		case "/invalid", "/wrong":
			_, _ = w.Write([]byte("not an image"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	for _, path := range []string{"/page", "/missing", "/large"} {
		if got := findFavicon(context.Background(), server.Client(), server.URL+path); !bytes.Equal(got, pngBytes.Bytes()) {
			t.Fatalf("%s: expected PNG icon, got %d bytes", path, len(got))
		}
	}
	if got := findFavicon(context.Background(), server.Client(), "file:///etc/passwd"); got != nil {
		t.Fatal("accepted non-HTTP URL")
	}
}

func TestFaviconLimitIsSeparate(t *testing.T) {
	const userID = int64(987654321)
	now := time.Now()
	for i := 0; i < 240; i++ {
		if !allowFaviconRequest(userID, now) {
			t.Fatalf("request %d unexpectedly denied", i)
		}
	}
	if allowFaviconRequest(userID, now) {
		t.Fatal("favicon limit was not enforced")
	}
	if !allowFaviconRequest(userID, now.Add(time.Minute)) {
		t.Fatal("favicon limit did not reset")
	}
}

func TestPublicFaviconAddresses(t *testing.T) {
	for _, tc := range []struct {
		address string
		allowed bool
	}{
		{"8.8.8.8", true}, {"2606:4700:4700::1111", true},
		{"127.0.0.1", false}, {"::1", false}, {"::ffff:127.0.0.1", false},
		{"10.1.2.3", false}, {"100.64.1.1", false}, {"169.254.169.254", false},
		{"192.168.1.1", false}, {"198.18.0.1", false}, {"2001:db8::1", false},
		{"2002:7f00:1::", false}, {"fc00::1", false}, {"64:ff9b::7f00:1", false},
	} {
		if got := publicAddress(netip.MustParseAddr(tc.address)); got != tc.allowed {
			t.Errorf("%s: got %v, want %v", tc.address, got, tc.allowed)
		}
	}
}

func TestFaviconEndpoint(t *testing.T) {
	repo := &fakeMonitors{items: []store.Monitor{}}
	handler := NewWithStorageDirs(&fakeAuth{}, "http://localhost:3000", t.TempDir(), t.TempDir(), repo)
	for _, tc := range []struct {
		token, body string
		status      int
	}{
		{"", `{"url":"https://example.com"}`, http.StatusUnauthorized},
		{"jwt", `{"url":"file:///etc/passwd"}`, http.StatusBadRequest},
		{"jwt", `{"url":"http://127.0.0.1/favicon.png"}`, http.StatusNoContent},
	} {
		req := httptest.NewRequest(http.MethodPost, "/monitors/favicon", strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		if tc.token != "" {
			req.Header.Set("Authorization", "Bearer "+tc.token)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != tc.status {
			t.Errorf("%s: got %d, want %d", tc.body, w.Code, tc.status)
		}
	}
}
