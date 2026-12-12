package server

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/backup"
	"farms/internal/db"
)

func TestGrowthCommands(t *testing.T) {
	t.Setenv("TELEGRAM_CHAT_ID", "")
	t.Setenv("AUTOPILOT_ENABLED", "false")
	t.Setenv("JITTER_MIN_MINUTES", "-15")
	t.Setenv("JITTER_MAX_MINUTES", "25")
	t.Setenv("HTTP_ADDR", "127.0.0.1:8080")
	s, store, _ := newTestServer(t)
	ctx := context.Background()
	if s.loop == nil {
		t.Fatal("missing scheduler")
	}
	if s.loop.Settings.Enabled {
		t.Fatal("must opt in")
	}
	for _, v := range []string{"on", "off"} {
		if !strings.Contains(s.command(ctx, "/autopilot", []string{v}), "Autopilot "+v) {
			t.Fatal(v)
		}
	}
	if !strings.Contains(s.command(ctx, "/stats", nil), "Shield") {
		t.Fatal("stats")
	}
	b, e := store.CreateBrand(ctx, db.Brand{Name: "B", Slug: "test", MarketCountry: "US", TargetTimezone: "UTC", Language: "en-US", Niche: "n"}, time.Now())
	if e != nil {
		t.Fatal(e)
	}
	a, e := store.CreateAccount(ctx, db.PlatformAccount{BrandID: b.ID, Handle: "@test", Platform: "youtube"}, time.Now())
	if e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(s.command(ctx, "/reset", []string{a.ID}), "HEALTHY") {
		t.Fatal("reset")
	}
}

func TestDaemonLifecycle(t *testing.T) {
	for k, v := range map[string]string{"TELEGRAM_CHAT_ID": "", "AUTOPILOT_ENABLED": "true", "JITTER_MIN_MINUTES": "-15", "JITTER_MAX_MINUTES": "25", "HTTP_ADDR": "127.0.0.1:8080"} {
		t.Setenv(k, v)
	}
	s, _, root := newTestServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- s.Daemon(ctx) }()
	deadline := time.Now().Add(5 * time.Second)
	for {
		select {
		case e := <-done:
			t.Fatalf("daemon stopped early %v", e)
		default:
		}
		if last, _ := backup.Latest(root); !last.IsZero() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no daily backup")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if s.command(ctx, "/autopilot", []string{"off"}) != "Autopilot off до перезапуску" {
		t.Fatal("off")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("shutdown timeout")
	}
	owner, e := db.AcquireDaemonLock(filepath.Join(root, "data", "scheduler.lock"))
	if e != nil {
		t.Fatal(e)
	}
	owner.Release()
}
