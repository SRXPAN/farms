package server

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"farms/internal/db"
	"farms/internal/diskguard"
	"farms/internal/orchestrator"
)

func TestMaintenanceStorageAndGuardedCache(t *testing.T) {
	s, store, root := newTestServer(t)
	h, ctx := s.Handler(), context.Background()
	source, _, err := store.AddOrGetSource(ctx, "https://youtu.be/dQw4w9WgXcQ", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	write := func(name string) {
		t.Helper()
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("test"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	remove := []string{"data/cache/src_done/transcript.json", "data/cache/src_done/llm/clip_0123456789abcdef01234567.json"}
	keep := []string{"data/cache/" + source.ID + "/transcript.json", "data/cache/src_done/llm/config.json",
		"data/cache/src_done/transcript.json.part", "data/cache/src_done/.env",
		"data/assets/topics/night/shot.mp4", "data/profiles/device/profile.bin",
		"backups/old.db", "logs/summary.txt", "temp/src_done/video.mp4", "outbox/package/video.mp4"}
	for _, name := range append(remove, keep...) {
		write(name)
	}
	measure := func() diskguard.Usage {
		t.Helper()
		rec := do(t, h, "GET", "/api/maintenance/storage", nil, nil)
		var data struct {
			Bytes diskguard.Usage
			At    string `json:"measured_at"`
		}
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &data) != nil || data.At == "" {
			t.Fatalf("measurement: %d %s", rec.Code, rec.Body)
		}
		return data.Bytes
	}
	before := measure()
	if before.Cache != 24 || before.Footage != 4 || before.Profiles != 4 || before.Backups != 4 || before.Other < 12 {
		t.Fatalf("workspace categories: %+v", before)
	}
	for _, stage := range []string{db.StageCollect, db.StageProduce} {
		lock, err := db.AcquireDaemonLock(db.StageLockPath(s.opts.LockPath, stage))
		if err != nil {
			t.Fatal(err)
		}
		rec := do(t, h, "POST", "/api/maintenance/cache", nil, nil)
		lock.Release()
		if rec.Code != http.StatusConflict {
			t.Fatalf("unprotected stage %s: %d", stage, rec.Code)
		}
	}
	if rec := do(t, h, "POST", "/api/maintenance/cache", nil, func(r *http.Request) { r.Header.Del("X-Factory-UI") }); rec.Code != http.StatusForbidden {
		t.Fatalf("unguarded endpoint: %d", rec.Code)
	}
	if got := measure(); got.Cache != before.Cache {
		t.Fatalf("busy cleanup removed cache: %+v", got)
	}
	rec := do(t, h, "POST", "/api/maintenance/cache", nil, nil)
	var data struct{ Files, Bytes int }
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &data) != nil || data.Files != 2 || data.Bytes != 8 {
		t.Fatalf("cleanup: %d %s", rec.Code, rec.Body)
	}
	if got := measure(); got.Cache != 16 {
		t.Errorf("stale storage: %+v", got)
	}
	for _, name := range keep {
		if _, err := os.Stat(filepath.Join(root, name)); err != nil {
			t.Errorf("removed %s", name)
		}
	}
	for _, name := range remove {
		if _, err := os.Stat(filepath.Join(root, name)); !os.IsNotExist(err) {
			t.Errorf("left %s", name)
		}
	}
}

func TestMaintenanceGPUTracksOnlyAcquiredLocks(t *testing.T) {
	s, _, _ := newTestServer(t)
	check := func(want bool) {
		t.Helper()
		rec := do(t, s.Handler(), "GET", "/api/maintenance", nil, nil)
		var m struct {
			GPU struct {
				Active bool
				Scope  string
			} `json:"gpu_lock"`
			Known bool `json:"leases_known"`
		}
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &m) != nil || m.GPU.Scope != "process" || m.GPU.Active != want || !m.Known {
			t.Fatalf("GPU activity want %v: %d %s", want, rec.Code, rec.Body)
		}
	}
	hold := func(key orchestrator.LockKey) func() {
		t.Helper()
		release, err := orchestrator.NewPools(1, 1, 1).AcquireOrdered(context.Background(), key)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(release)
		return release
	}
	hold(orchestrator.CPURenderLock())
	check(false)
	a := hold(orchestrator.GPULock())
	check(true)
	// There is one physical GPU: a second pool waits, and its queued request is not a holder.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, err := orchestrator.NewPools(1, 1, 1).AcquireOrdered(ctx, orchestrator.GPULock()); err == nil {
		t.Fatal("two pools hold the GPU at once")
	}
	check(true)
	a()
	a()
	check(false)
	b := hold(orchestrator.GPULock())
	check(true)
	b()
	check(false)
}
