package server

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"farms/internal/db"
	"farms/internal/pipeline"
)

func TestWatchdogReplacesAndJoinsOnShutdown(t *testing.T) {
	s, _, _ := newTestServer(t)
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Add(1)
		go func(start bool) {
			defer wg.Done()
			if err := s.setWatchdog(start); err != nil {
				t.Error(err)
			}
		}(i%3 != 0)
	}
	wg.Wait()
	if err := s.setWatchdog(true); err != nil {
		t.Fatal(err)
	}
	s.shutdownWatchdog()
	s.shutdownWatchdog()
	if s.watchdog.stop != nil || s.readWatchdogStatus(time.Now()).Active {
		t.Fatal("orphaned watchdog")
	}
	if err := s.setWatchdog(true); err == nil {
		t.Fatal("late start after shutdown")
	}
}

func TestJobCanceledOnlyOnServerShutdown(t *testing.T) {
	s, _, _ := newTestServer(t)
	exited := make(chan struct{})
	job := func(ctx context.Context) (*pipeline.RunSummary, string, error) {
		defer close(exited)
		<-ctx.Done()
		return nil, "", ctx.Err()
	}
	if _, err := s.startJob("test", true, job); err != nil {
		t.Fatal(err)
	}
	s.run.shutdown()
	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		t.Fatal("job outlived server")
	}
	s.run.wait()
	if _, err := s.startJob("late", true, job); err == nil {
		t.Fatal("late start during shutdown")
	}
}

func TestMaintenanceOpsEndpoints(t *testing.T) {
	s, store, root := newTestServer(t)
	h := s.Handler()
	ctx := context.Background()
	now := time.Now().UTC()

	// 1. Watchdog start/stop updates heartbeat file.
	rec := do(t, h, "POST", "/api/maintenance/watchdog", map[string]string{"action": "start"}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("watchdog start: %d %s", rec.Code, rec.Body)
	}
	var wdResp struct {
		OK       bool            `json:"ok"`
		Watchdog WatchdogRuntime `json:"watchdog"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &wdResp); err != nil || !wdResp.OK || !wdResp.Watchdog.Active {
		t.Fatalf("unexpected watchdog start response: %s", rec.Body)
	}
	rec = do(t, h, "POST", "/api/maintenance/watchdog", map[string]string{"action": "stop"}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("watchdog stop: %d %s", rec.Code, rec.Body)
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &wdResp)
	if wdResp.Watchdog.Active {
		t.Fatalf("expected watchdog stopped, got %+v", wdResp.Watchdog)
	}

	// 2. Telegram test without .env fails cleanly (400) rather than panicking or hitting network.
	rec = do(t, h, "POST", "/api/maintenance/telegram/test", map[string]any{}, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 without telegram keys, got %d %s", rec.Code, rec.Body)
	}

	// 3. Activity endpoint returns run state, queue counters, logs & events.
	rec = do(t, h, "GET", "/api/activity", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("activity: %d %s", rec.Code, rec.Body)
	}
	var act struct {
		Queued map[string]int `json:"queued"`
		Logs   []feedItem     `json:"logs"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &act); err != nil || act.Queued == nil {
		t.Fatalf("bad activity payload: %s", rec.Body)
	}

	// 4. Doctor returns configurable .env keys only (never gpu/disk/tts).
	rec = do(t, h, "GET", "/api/doctor", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("doctor: %d", rec.Code)
	}
	var doc struct {
		EnvHints map[string][]string `json:"env_hints"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &doc)
	for _, forbidden := range []string{"gpu", "disk", "ctranslate2", "tts:kokoro"} {
		if _, ok := doc.EnvHints[forbidden]; ok {
			t.Fatalf("env_hints must not expose non-integration check %q", forbidden)
		}
	}

	// 5. Snapshot list exposes backup filename & restore works safely.
	keep, err := store.CreateBrand(ctx, db.Brand{ID: "br_keep", Slug: "keep", Name: "Keep", Niche: "tech", Language: "en-US", MarketCountry: "US", Status: "ACTIVE"}, now)
	if err != nil {
		t.Fatal(err)
	}
	snapName := "factory_20260101_000001.db"
	snapPath := filepath.Join(root, "backups", snapName)
	_ = os.MkdirAll(filepath.Dir(snapPath), 0o755)
	if _, err := store.Writer().ExecContext(ctx, `VACUUM INTO ?`, snapPath); err != nil {
		t.Fatalf("vacuum backup: %v", err)
	}
	if _, err := store.CreateBrand(ctx, db.Brand{ID: "br_drop", Slug: "drop", Name: "Drop", Niche: "tech", Language: "de-DE", MarketCountry: "DE", Status: "ACTIVE"}, now); err != nil {
		t.Fatal(err)
	}
	snaps := recentSnapshots(root)
	if len(snaps) == 0 || snaps[0].Name != snapName {
		t.Fatalf("expected snapshot name %q, got %+v", snapName, snaps)
	}
	rec = do(t, h, "POST", "/api/maintenance/backup/restore", map[string]string{"name": snapName}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("restore backup: %d %s", rec.Code, rec.Body)
	}
	brands, _ := store.ListBrands(ctx)
	if len(brands) != 1 || brands[0].ID != keep.ID {
		t.Fatalf("expected restored DB with only %s, got %+v", keep.ID, brands)
	}
}
