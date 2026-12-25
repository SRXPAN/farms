package healthchecks_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"farms/internal/config"
	"farms/internal/healthchecks"
	"farms/internal/pipeline"
	"farms/internal/scheduler"
)

func TestFromConfigNilWhenEmpty(t *testing.T) {
	t.Setenv("HEALTHCHECKS_CYCLE_URL", "")
	t.Setenv("HEALTHCHECKS_BACKUP_URL", "")
	if got := healthchecks.FromConfig(config.Config{}); got != nil {
		t.Fatalf("expected nil client when URLs are empty, got %v", got)
	}
}

func TestFromConfigEnforcesHTTPS(t *testing.T) {
	const secretURL = "http://hc.internal/secret-uuid-12345"
	cfg := config.Config{Extras: map[string]string{"HEALTHCHECKS_CYCLE_URL": secretURL}}
	c := healthchecks.FromConfig(cfg)
	if c == nil {
		t.Fatal("expected non-nil client when URL is set")
	}
	err := c.PingCycle(context.Background())
	if err == nil {
		t.Fatal("expected error for non-https URL in production")
	}
	if strings.Contains(err.Error(), secretURL) || strings.Contains(err.Error(), "secret-uuid-12345") {
		t.Fatalf("error leaked secret URL: %q", err.Error())
	}
	if strings.Contains(c.String(), "secret-uuid-12345") {
		t.Fatalf("String() leaked secret URL: %q", c.String())
	}
}

func TestZeroPayloadAndEmptyNoop(t *testing.T) {
	var hits atomic.Int32
	var gotMethod, gotUA, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		gotMethod = r.Method
		gotUA = r.Header.Get("User-Agent")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	// Empty URLs are no-ops.
	empty := healthchecks.NewForTest("", "", srv.Client())
	if err := empty.PingCycle(context.Background()); err != nil {
		t.Fatalf("empty cycle ping failed: %v", err)
	}
	if err := empty.PingBackup(context.Background()); err != nil {
		t.Fatalf("empty backup ping failed: %v", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("expected 0 requests for empty URLs, got %d", hits.Load())
	}

	var nilClient *healthchecks.Client
	if err := nilClient.PingCycle(context.Background()); err != nil {
		t.Fatalf("nil client PingCycle failed: %v", err)
	}
	if err := nilClient.PingBackup(context.Background()); err != nil {
		t.Fatalf("nil client PingBackup failed: %v", err)
	}

	c := healthchecks.NewForTest(srv.URL+"/cycle-secret", srv.URL+"/backup-secret", srv.Client())
	if err := c.PingCycle(context.Background()); err != nil {
		t.Fatalf("PingCycle failed: %v", err)
	}
	if gotMethod != http.MethodPost || gotUA != "Frankenstein-Farm/1.0" || gotBody != "" {
		t.Fatalf("unexpected request: method=%q ua=%q body=%q", gotMethod, gotUA, gotBody)
	}
	if err := c.PingBackup(context.Background()); err != nil {
		t.Fatalf("PingBackup failed: %v", err)
	}
	if hits.Load() != 2 || gotBody != "" {
		t.Fatalf("expected 2 empty pings, got hits=%d body=%q", hits.Load(), gotBody)
	}
}

func TestErrorsNeverLeakSecretURL(t *testing.T) {
	const secretToken = "ultra-secret-hc-token-999"
	const secretBody = "internal-body-leak-777"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, secretBody, http.StatusInternalServerError)
	}))
	defer srv.Close()

	c := healthchecks.NewForTest(srv.URL+"/"+secretToken, "", srv.Client())
	err := c.PingCycle(context.Background())
	if err == nil {
		t.Fatal("expected HTTP 500 error")
	}
	msg := err.Error()
	if !strings.Contains(msg, "500") {
		t.Fatalf("expected status 500 in error, got %q", msg)
	}
	if strings.Contains(msg, secretToken) || strings.Contains(msg, srv.URL) || strings.Contains(msg, secretBody) {
		t.Fatalf("error leaked secret details: %q", msg)
	}

	// Transport error must also never leak the URL.
	srv.Close()
	err = c.PingCycle(context.Background())
	if err == nil {
		t.Fatal("expected network error after server close")
	}
	msg = err.Error()
	if strings.Contains(msg, secretToken) || strings.Contains(msg, srv.URL) {
		t.Fatalf("network error leaked secret URL: %q", msg)
	}
}

func TestNoRedirectFollowed(t *testing.T) {
	var targetHits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()

	redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer redir.Close()

	c := healthchecks.NewForTest(redir.URL+"/secret", "", nil)
	err := c.PingCycle(context.Background())
	if err == nil || !strings.Contains(err.Error(), "302") {
		t.Fatalf("expected HTTP 302 error without following redirect, got %v", err)
	}
	if targetHits.Load() != 0 {
		t.Fatalf("redirect target must not be called, got %d hits", targetHits.Load())
	}
}

func TestSchedulerPingsCycleWhenPausedOrEmpty(t *testing.T) {
	pinged := make(chan struct{}, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.Method != http.MethodPost || len(b) != 0 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		select {
		case pinged <- struct{}{}:
		default:
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Autopilot disabled (planned pause) and nil Store (empty queue).
	loop := scheduler.New(pipeline.PassOptions{}, config.Growth{Enabled: false, Tick: 25 * time.Millisecond}, nil)
	loop.Healthchecks = healthchecks.NewForTest(srv.URL+"/cycle-secret", "", srv.Client())

	done := make(chan struct{})
	go func() {
		defer close(done)
		loop.Run(ctx)
	}()

	select {
	case <-pinged:
	case <-time.After(2 * time.Second):
		t.Fatal("expected cycle ping even while autopilot is paused / queue is empty")
	}

	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("scheduler loop did not exit on cancel")
	}
}
