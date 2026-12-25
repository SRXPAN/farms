package server

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestHealthReportsReadinessAndPort(t *testing.T) {
	s, _, root := newTestServer(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx, ln, nil) }()
	port := ln.Addr().(*net.TCPAddr).Port
	resp := waitHealth(t, ln.Addr().String())
	var h healthResponse
	if err := json.NewDecoder(resp.Body).Decode(&h); err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if !h.OK || h.Version != "test" || h.Port != port || h.Root != root || h.Migration == "" {
		t.Fatalf("health = %+v, want ok, version, port %d, root and migration", h, port)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestShutdownNeedsTokenAndStopsServe(t *testing.T) {
	s, _, _ := newTestServer(t)
	h := s.Handler()
	if rec := do(t, h, "POST", "/api/system/shutdown", nil, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("no token configured: %d, want 404", rec.Code)
	}
	token := strings.Repeat("ab", 32)
	s.opts.ShutdownToken = token
	wrong := func(r *http.Request) { r.Header.Set("X-Factory-Token", strings.Repeat("cd", 32)) }
	if rec := do(t, h, "POST", "/api/system/shutdown", nil, wrong); rec.Code != http.StatusForbidden {
		t.Fatalf("wrong token: %d, want 403", rec.Code)
	}
	noUI := func(r *http.Request) { r.Header.Del("X-Factory-UI"); r.Header.Set("X-Factory-Token", token) }
	if rec := do(t, h, "POST", "/api/system/shutdown", nil, noUI); rec.Code != http.StatusForbidden {
		t.Fatalf("missing X-Factory-UI: %d, want 403", rec.Code)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- s.Serve(context.Background(), ln, nil) }()
	waitHealth(t, ln.Addr().String()).Body.Close()
	req, _ := http.NewRequest("POST", "http://"+ln.Addr().String()+"/api/system/shutdown", nil)
	req.Header.Set("X-Factory-UI", "1")
	req.Header.Set("X-Factory-Token", token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("shutdown: %d, want 202", resp.StatusCode)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Serve did not stop after shutdown")
	}
}

func waitHealth(t *testing.T, addr string) *http.Response {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		resp, err := http.Get("http://" + addr + "/api/health")
		if err == nil && resp.StatusCode == http.StatusOK {
			return resp
		}
		if err == nil {
			_ = resp.Body.Close()
		}
		if time.Now().After(deadline) {
			t.Fatalf("health not ready: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
