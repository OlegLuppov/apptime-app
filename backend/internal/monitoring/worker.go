// Package monitoring runs durable URL checks against public HTTP(S) services.
package monitoring

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"log"
	"net"
	"net/http"
	"net/url"
	"sync"
	"sync/atomic"
	"time"

	"apptime/backend/internal/publichttp"
	"apptime/backend/internal/store"
)

type Repository interface {
	ClaimMonitor(context.Context) (store.Monitor, bool, error)
	CompleteMonitor(context.Context, store.Monitor, store.CheckResult) (bool, error)
	PruneMonitorHistory(context.Context) (int64, error)
}

// Check performs a GET, classifying transport errors without exposing target URLs in logs.
func Check(ctx context.Context, client *http.Client, address string) store.CheckResult {
	checkCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	result := store.CheckResult{}
	u, parseErr := url.Parse(address)
	if parseErr != nil || !publichttp.ValidURL(u) {
		category := "blocked_target"
		return store.CheckResult{CheckedAt: time.Now().UTC(), Error: &category}
	}
	req, err := http.NewRequestWithContext(checkCtx, http.MethodGet, address, nil)
	if err == nil {
		req.Header.Set("User-Agent", "Apptime-Monitor/1.0")
		var response *http.Response
		response, err = client.Do(req)
		if response != nil {
			code := response.StatusCode
			result.HTTPCode = &code
			response.Body.Close()
		}
	}
	result.CheckedAt = time.Now().UTC()
	if err != nil {
		category := errorCategory(err)
		result.Error = &category
	}
	return result
}

func errorCategory(err error) string {
	var dns *net.DNSError
	var network net.Error
	var certificate *tls.CertificateVerificationError
	var unknownAuthority x509.UnknownAuthorityError
	switch {
	case errors.Is(err, publichttp.ErrBlockedTarget):
		return "blocked_target"
	case errors.Is(err, publichttp.ErrRedirect):
		return "redirect"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.As(err, &dns):
		return "dns"
	case errors.As(err, &certificate), errors.As(err, &unknownAuthority):
		return "tls"
	case errors.As(err, &network) && network.Timeout():
		return "timeout"
	default:
		return "network"
	}
}

// Run blocks until shutdown, with a bounded pool and independent retention cleanup.
func Run(ctx context.Context, repo Repository, workers int) {
	client := publichttp.NewClient()
	defer client.CloseIdleConnections()
	run(ctx, repo, workers, client)
}

func run(ctx context.Context, repo Repository, workers int, client *http.Client) {
	var group sync.WaitGroup
	runner := checkRunner{repo: repo, client: client}
	group.Add(1)
	go func() {
		defer group.Done()
		slots := make(chan struct{}, workers)
		var checks sync.WaitGroup
		defer checks.Wait()
		for ctx.Err() == nil {
			select {
			case slots <- struct{}{}:
			case <-ctx.Done():
				return
			}
			claimCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			monitor, found, err := repo.ClaimMonitor(claimCtx)
			cancel()
			if err != nil || !found {
				<-slots
				delay := 250 * time.Millisecond
				if err != nil {
					log.Printf("monitor claim failed: %v", err)
					delay = time.Second
				}
				if !pause(ctx, delay) {
					return
				}
				continue
			}
			checks.Add(1)
			go func() {
				defer checks.Done()
				defer func() { <-slots }()
				runner.check(ctx, monitor)
			}()
		}
	}()

	group.Add(1)
	go func() {
		defer group.Done()
		cleanup := time.NewTicker(time.Hour)
		defer cleanup.Stop()
		report := time.NewTicker(time.Minute)
		defer report.Stop()
		prune(ctx, repo)
		for {
			select {
			case <-ctx.Done():
				return
			case <-cleanup.C:
				prune(ctx, repo)
			case <-report.C:
				log.Printf("monitoring completed=%d save_errors=%d request_ms=%d schedule_lag_ms=%d workers=%d",
					runner.completed.Swap(0), runner.failed.Swap(0), runner.requestMillis.Swap(0), runner.lagMillis.Swap(0), workers)
			}
		}
	}()
	group.Wait()
}

type checkRunner struct {
	repo          Repository
	client        *http.Client
	completed     atomic.Int64
	failed        atomic.Int64
	requestMillis atomic.Int64
	lagMillis     atomic.Int64
}

func (runner *checkRunner) check(ctx context.Context, monitor store.Monitor) {
	started := time.Now()
	if lag := started.Sub(monitor.NextCheckAt); lag > 0 {
		runner.lagMillis.Add(lag.Milliseconds())
	}
	outcome := Check(ctx, runner.client, monitor.URL)
	runner.requestMillis.Add(time.Since(started).Milliseconds())
	if ctx.Err() != nil {
		return
	}
	// Retry the same outcome, not the GET, while the original lease remains valid.
	for ctx.Err() == nil {
		saveCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		accepted, err := runner.repo.CompleteMonitor(saveCtx, monitor, outcome)
		cancel()
		if err == nil {
			if accepted {
				runner.completed.Add(1)
			}
			break
		}
		runner.failed.Add(1)
		log.Printf("monitor %d save failed: %v", monitor.ID, err)
		if time.Since(started) > 20*time.Second || !pause(ctx, time.Second) {
			break
		}
	}
}

func pause(ctx context.Context, duration time.Duration) bool {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func prune(ctx context.Context, repo Repository) {
	for ctx.Err() == nil {
		cleanupCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		count, err := repo.PruneMonitorHistory(cleanupCtx)
		cancel()
		if err != nil {
			log.Printf("monitor retention failed: %v", err)
			return
		}
		if count < 1000 || !pause(ctx, 50*time.Millisecond) {
			return
		}
	}
}
