package monitoring

import (
	"context"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"apptime/backend/internal/publichttp"
	"apptime/backend/internal/store"
)

func TestCheck(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("unexpected method or credentials")
		}
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, "/ok?token=retained", 302)
		case "/ok":
			if r.URL.RawQuery != "token=retained" {
				t.Error("query was discarded")
			}
			w.WriteHeader(200)
		case "/slow":
			<-r.Context().Done()
		default:
			w.WriteHeader(503)
		}
	}))
	defer server.Close()
	for _, path := range []string{"/ok?token=retained", "/redirect", "/error"} {
		result := Check(context.Background(), server.Client(), server.URL+path)
		code := 200
		if path == "/error" {
			code = 503
		}
		if result.Error != nil || result.HTTPCode == nil || *result.HTTPCode != code || result.CheckedAt.IsZero() {
			t.Fatalf("%s: %+v", path, result)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	result := Check(ctx, server.Client(), server.URL+"/slow")
	if result.Error == nil || *result.Error != "timeout" {
		t.Fatalf("timeout: %+v", result)
	}
	result = Check(context.Background(), publichttp.NewClient(), "http://127.0.0.1/")
	if result.Error == nil || *result.Error != "blocked_target" {
		t.Fatalf("SSRF: %+v", result)
	}
}

type workerRepo struct {
	sync.Mutex
	items    []store.Monitor
	results  []store.CheckResult
	failOnce bool
	claims   int
}

func (repo *workerRepo) ClaimMonitor(context.Context) (store.Monitor, bool, error) {
	repo.Lock()
	defer repo.Unlock()
	repo.claims++
	if len(repo.items) == 0 {
		return store.Monitor{}, false, nil
	}
	monitor := repo.items[0]
	repo.items = repo.items[1:]
	return monitor, true, nil
}

func (repo *workerRepo) CompleteMonitor(_ context.Context, _ store.Monitor, result store.CheckResult) (bool, error) {
	repo.Lock()
	defer repo.Unlock()
	if repo.failOnce {
		repo.failOnce = false
		return false, errors.New("temporary database error")
	}
	repo.results = append(repo.results, result)
	return true, nil
}

func (repo *workerRepo) PruneMonitorHistory(context.Context) (int64, error) { return 0, nil }

func TestWorkersRetryPersistenceAndShutdown(t *testing.T) {
	var mutex sync.Mutex
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mutex.Lock()
		requests++
		mutex.Unlock()
		w.WriteHeader(200)
	}))
	defer server.Close()
	repo := &workerRepo{items: []store.Monitor{{ID: 1, URL: server.URL, NextCheckAt: time.Now()}}, failOnce: true}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() { run(ctx, repo, 2, server.Client()); close(done) }()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		repo.Lock()
		completed := len(repo.results)
		repo.Unlock()
		if completed == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("workers did not stop")
	}
	mutex.Lock()
	defer mutex.Unlock()
	repo.Lock()
	defer repo.Unlock()
	if requests != 1 || len(repo.results) != 1 {
		t.Fatalf("retry repeated GET or lost result: %d %d", requests, len(repo.results))
	}
	if repo.claims > 10 {
		t.Fatalf("idle pool over-polled DB: %d", repo.claims)
	}
}

func TestWorkersRespectPoolAndCancelActiveRequests(t *testing.T) {
	var mutex sync.Mutex
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mutex.Lock()
		requests++
		mutex.Unlock()
		<-r.Context().Done()
	}))
	defer server.Close()
	repo := &workerRepo{items: []store.Monitor{
		{ID: 1, URL: server.URL}, {ID: 2, URL: server.URL}, {ID: 3, URL: server.URL},
	}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() { run(ctx, repo, 2, server.Client()); close(done) }()
	time.Sleep(300 * time.Millisecond)
	mutex.Lock()
	count := requests
	mutex.Unlock()
	repo.Lock()
	remaining := len(repo.items)
	repo.Unlock()
	if count != 2 || remaining != 1 {
		t.Fatalf("pool exceeded: requests=%d remaining=%d", count, remaining)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("active checks did not stop")
	}
	repo.Lock()
	defer repo.Unlock()
	if len(repo.results) != 0 {
		t.Fatal("shutdown recorded a false failure")
	}
}

func TestErrorCategories(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&net.DNSError{Err: "no such host"}, "dns"},
		{x509.UnknownAuthorityError{}, "tls"},
		{context.DeadlineExceeded, "timeout"},
		{publichttp.ErrRedirect, "redirect"},
		{publichttp.ErrBlockedTarget, "blocked_target"},
		{errors.New("connection reset"), "network"},
	} {
		if got := errorCategory(tc.err); got != tc.want {
			t.Errorf("%v: %s, want %s", tc.err, got, tc.want)
		}
	}
}
