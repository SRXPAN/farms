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
)

type maintenanceStatusPayload struct {
	StageLeases []db.StageLeaseInfo `json:"stage_leases"`
	Watchdog    WatchdogRuntime     `json:"watchdog"`
	SingBox     SingBoxRuntime      `json:"singbox"`
}

func fetchMaintenanceStatus(t *testing.T, s *Server) maintenanceStatusPayload {
	t.Helper()
	rec := do(t, s.Handler(), http.MethodGet, "/api/maintenance", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/maintenance: code=%d body=%s", rec.Code, rec.Body.String())
	}
	var payload maintenanceStatusPayload
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode /api/maintenance: %v (%s)", err, rec.Body.String())
	}
	return payload
}

func TestMaintenanceStatusTelemetry(t *testing.T) {
	s, store, root := newTestServer(t)
	ctx := context.Background()

	// 1. Default state: 3 inactive stage leases, inactive watchdog, stopped sing-box.
	got := fetchMaintenanceStatus(t, s)
	if len(got.StageLeases) != 3 {
		t.Fatalf("expected 3 canonical stage leases, got %+v", got.StageLeases)
	}
	for _, lease := range got.StageLeases {
		if lease.Active {
			t.Fatalf("expected inactive lease by default, got %+v", lease)
		}
	}
	if got.Watchdog.Active || got.SingBox.Running || got.SingBox.Routes != 0 {
		t.Fatalf("unexpected default runtime state: %+v", got)
	}

	// 2. Active stage lease on produce + fresh watchdog heartbeat.
	lease, err := store.AcquireStageLease(ctx, filepath.Join(root, "data", "factory.lock"), db.StageProduce, time.Minute)
	if err != nil {
		t.Fatalf("AcquireStageLease: %v", err)
	}
	defer func() { _ = lease.Release() }()

	hbPath := filepath.Join(root, "logs", "watchdog_heartbeat.json")
	if err := os.MkdirAll(filepath.Dir(hbPath), 0o755); err != nil {
		t.Fatal(err)
	}
	freshHB, _ := json.Marshal(map[string]any{
		"pid":         4242,
		"addr":        "127.0.0.1:8080",
		"last_ok_utc": time.Now().UTC().Add(-30 * time.Second).Format(time.RFC3339),
		"restarts":    2,
	})
	if err := os.WriteFile(hbPath, freshHB, 0o600); err != nil {
		t.Fatal(err)
	}

	got = fetchMaintenanceStatus(t, s)
	if got.StageLeases[0].Stage != db.StageCollect || got.StageLeases[0].Active ||
		got.StageLeases[1].Stage != db.StageProduce || !got.StageLeases[1].Active ||
		got.StageLeases[2].Stage != db.StagePublish || got.StageLeases[2].Active {
		t.Fatalf("unexpected stage leases: %+v", got.StageLeases)
	}
	if !got.Watchdog.Active || got.Watchdog.PID != 4242 || got.Watchdog.Addr != "127.0.0.1:8080" || got.Watchdog.Restarts != 2 {
		t.Fatalf("expected active watchdog, got %+v", got.Watchdog)
	}

	// 3. Stale watchdog heartbeat (> 3m old) reports active: false.
	staleHB, _ := json.Marshal(map[string]any{
		"pid":         4242,
		"addr":        "127.0.0.1:8080",
		"last_ok_utc": time.Now().UTC().Add(-4 * time.Minute).Format(time.RFC3339),
		"restarts":    2,
	})
	if err := os.WriteFile(hbPath, staleHB, 0o600); err != nil {
		t.Fatal(err)
	}
	got = fetchMaintenanceStatus(t, s)
	if got.Watchdog.Active || got.Watchdog.PID != 4242 {
		t.Fatalf("expected stale watchdog active=false, got %+v", got.Watchdog)
	}
}

func TestSingBoxGatewaySkipsCleanlyWithoutBinary(t *testing.T) {
	s, store, root := newTestServer(t)
	ctx := context.Background()
	now := time.Now().UTC()
	if _, err := store.UpsertScannedDevices(ctx, []db.ScannedDevice{{Serial: "SER1", Model: "Pixel"}}, now); err != nil {
		t.Fatal(err)
	}
	devs, err := store.ListDevices(ctx)
	if err != nil || len(devs) != 1 {
		t.Fatalf("ListDevices: %v %+v", err, devs)
	}
	if _, err := store.UpdateDeviceWiFiProxy(ctx, devs[0].ID, "PROXY_TEST_1", "127.0.0.1", 18100, now); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SINGBOX_PATH", filepath.Join(root, "missing-sing-box.exe"))
	stop := s.startSingBoxGateway(ctx)
	defer stop()
	if st := s.singboxStatus(); st.Running || st.Routes != 0 {
		t.Fatalf("expected clean skip when sing-box missing, got %+v", st)
	}
}

func TestAutopilotPersistFalseDoesNotOverrideEnv(t *testing.T) {
	t.Setenv("JITTER_MIN_MINUTES", "-15")
	t.Setenv("JITTER_MAX_MINUTES", "25")
	t.Setenv("HTTP_ADDR", "127.0.0.1:8080")
	t.Setenv("AUTOPILOT_ENABLED", "false")
	t.Setenv("AUTOPILOT_PERSIST", "false")

	s, store, _ := newTestServer(t)
	ctx := context.Background()
	if err := store.SetRuntimeState(ctx, "autopilot_enabled", "true", time.Now()); err != nil {
		t.Fatal(err)
	}
	s.prepareLoop()
	if s.loop == nil || s.loop.Settings.Enabled || s.loop.Settings.Persist {
		t.Fatalf("expected AUTOPILOT_PERSIST=false to honor AUTOPILOT_ENABLED=false, got %+v", s.loop)
	}
	if msg := s.command(ctx, "/autopilot", []string{"on"}); msg != "Autopilot on" {
		t.Fatalf("unexpected command reply: %q", msg)
	}
	if saved, ok, err := store.GetRuntimeState(ctx, "autopilot_enabled"); err != nil || !ok || saved != "true" {
		t.Fatalf("runtime_state must remain untouched when Persist=false: saved=%q ok=%v err=%v", saved, ok, err)
	}
	if err := store.SetRuntimeState(ctx, "autopilot_enabled", "false", time.Now()); err != nil {
		t.Fatal(err)
	}
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); s.loop.Run(runCtx) }()
	defer func() { cancel(); <-done }()
	for !s.loop.Status().Online {
		time.Sleep(time.Millisecond)
	}
	rec := do(t, s.Handler(), http.MethodPost, "/api/autopilot", map[string]string{"action": "on"}, nil)
	if rec.Code != http.StatusOK || !s.loop.Status().Enabled {
		t.Fatalf("POST /api/autopilot on failed: code=%d body=%s", rec.Code, rec.Body.String())
	}
	if saved, ok, err := store.GetRuntimeState(ctx, "autopilot_enabled"); err != nil || !ok || saved != "false" {
		t.Fatalf("API toggle must not mutate runtime_state when Persist=false: saved=%q ok=%v err=%v", saved, ok, err)
	}
}
