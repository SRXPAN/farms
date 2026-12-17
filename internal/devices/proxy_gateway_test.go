package devices_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/devices"
	"farms/internal/doctor"
	"farms/internal/orchestrator"
	"farms/migrations"
)

func TestMaskProxyURL(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"http://alice:s3cr3t@1.2.3.4:8080", "http://***@1.2.3.4:8080"},
		{"socks5://bob:p%40ss@10.0.0.1:1080", "socks5://***@10.0.0.1:1080"},
		{"https://proxy.example.com:8443", "https://proxy.example.com:8443"},
		{"", ""},
	} {
		if got := devices.MaskProxyURL(tc.in); got != tc.want {
			t.Errorf("MaskProxyURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestBuildSingBoxConfigMultiDeviceAndRedaction(t *testing.T) {
	root := t.TempDir()
	cfg := config.Config{
		Extras: map[string]string{
			"SINGBOX_BIND_HOST": "127.0.0.1",
			"SINGBOX_PORT_BASE": "18200",
			"PROXY_A":           "http://userA:secretPassA@10.10.0.1:8080",
			"PROXY_B":           "socks5://userB:secretPassB@10.10.0.2:1080",
			"PROXY_C":           "https://10.10.0.3:8443",
		},
	}

	emptyPlan, err := devices.BuildSingBoxConfig(root, cfg, []db.AndroidDevice{{ID: "dev0", Serial: "S0"}})
	if err != nil {
		t.Fatalf("empty proxy devices should not error: %v", err)
	}
	if len(emptyPlan.Routes) != 0 || emptyPlan.ConfigPath != "" {
		t.Fatalf("expected empty plan, got %+v", emptyPlan)
	}

	devs := []db.AndroidDevice{
		{ID: "dev1", Serial: "SER1", Label: "Phone 1", ProxyEnvKey: "PROXY_A"},
		{ID: "dev_skip", Serial: "SER_SKIP", Label: "Direct", ProxyEnvKey: ""},
		{ID: "dev2", Serial: "SER2", Label: "Phone 2", ProxyEnvKey: "PROXY_B"},
		{ID: "dev3", Serial: "SER3", Label: "Phone 3", ProxyEnvKey: "PROXY_C"},
	}
	plan, err := devices.BuildSingBoxConfig(root, cfg, devs)
	if err != nil {
		t.Fatalf("BuildSingBoxConfig: %v", err)
	}

	wantPath := filepath.Join(root, "temp", "singbox", "config.json")
	if plan.ConfigPath != wantPath {
		t.Fatalf("ConfigPath = %q, want %q", plan.ConfigPath, wantPath)
	}
	if _, err := os.Stat(wantPath + ".part"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("atomic temp file .part must not remain: %v", err)
	}
	if len(plan.Routes) != 3 {
		t.Fatalf("len(Routes) = %d, want 3", len(plan.Routes))
	}
	for i, wantPort := range []int{18200, 18201, 18202} {
		r := plan.Routes[i]
		if r.ListenHost != "127.0.0.1" || r.ListenPort != wantPort {
			t.Errorf("route[%d] listen = %s:%d, want 127.0.0.1:%d", i, r.ListenHost, r.ListenPort, wantPort)
		}
		if strings.Contains(r.UpstreamMasked, "secretPass") || strings.Contains(r.UpstreamMasked, "userA") || strings.Contains(r.UpstreamMasked, "userB") {
			t.Errorf("route[%d] leaked credentials: %q", i, r.UpstreamMasked)
		}
	}
	if plan.Routes[0].UpstreamMasked != "http://***@10.10.0.1:8080" || plan.Routes[1].UpstreamMasked != "socks5://***@10.10.0.2:1080" {
		t.Errorf("unexpected masked upstreams: %+v", plan.Routes[:2])
	}

	raw, err := os.ReadFile(plan.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		Log       map[string]any   `json:"log"`
		Inbounds  []map[string]any `json:"inbounds"`
		Outbounds []map[string]any `json:"outbounds"`
		Route     struct {
			Rules []map[string]any `json:"rules"`
			Final string           `json:"final"`
		} `json:"route"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if len(parsed.Inbounds) != 3 || len(parsed.Outbounds) != 4 || len(parsed.Route.Rules) != 3 {
		t.Fatalf("unexpected counts: in=%d out=%d rules=%d", len(parsed.Inbounds), len(parsed.Outbounds), len(parsed.Route.Rules))
	}
	if parsed.Inbounds[0]["type"] != "mixed" || int(parsed.Inbounds[0]["listen_port"].(float64)) != 18200 ||
		parsed.Outbounds[0]["type"] != "http" || parsed.Outbounds[0]["password"] != "secretPassA" ||
		parsed.Outbounds[1]["type"] != "socks" || parsed.Outbounds[3]["type"] != "direct" ||
		parsed.Route.Rules[1]["outbound"] != "out-1" || parsed.Route.Final != "direct" {
		t.Errorf("unexpected sing-box config: %+v", parsed)
	}
}

func TestBuildSingBoxConfigInvalidProxyKeyErrors(t *testing.T) {
	root := t.TempDir()
	for _, tc := range []struct {
		name string
		cfg  config.Config
		key  string
	}{
		{"invalid key format", config.Config{}, "http://raw:secret@1.2.3.4:8080"},
		{"missing env key", config.Config{}, "PROXY_MISSING"},
		{"malformed proxy url", config.Config{Extras: map[string]string{"PROXY_BAD": "ftp://u:p@host:21"}}, "PROXY_BAD"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := devices.BuildSingBoxConfig(root, tc.cfg, []db.AndroidDevice{{ID: "d1", Serial: "S1", ProxyEnvKey: tc.key}})
			if err == nil {
				t.Fatal("expected error")
			}
			if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "u:p@") {
				t.Fatalf("error must not leak credentials: %v", err)
			}
		})
	}
}

func TestSetDeviceWiFiProxyViaExecute(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	store, err := db.Open(filepath.Join(root, "data", "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.MigrateFS(ctx, migrations.FS); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	scanned, err := store.UpsertScannedDevices(ctx, []db.ScannedDevice{{Serial: "SER99", State: "device", Model: "Pixel"}}, now)
	if err != nil || len(scanned) != 1 {
		t.Fatalf("UpsertScannedDevices: %+v, err=%v", scanned, err)
	}
	dev := scanned[0]

	var calls []map[string]any
	svc := devices.Service{
		Root:  root,
		Store: store,
		Pools: orchestrator.NewPools(1, 2, 2),
		Execute: func(_ context.Context, _ string, _ string, _ []orchestrator.LockKey, _ func(context.Context) error, _ string, payload map[string]any) (map[string]any, error) {
			calls = append(calls, payload)
			return map[string]any{"status": "OK"}, nil
		},
	}

	if _, err := svc.SetDeviceWiFiProxy(ctx, dev.ID, true); err == nil {
		t.Fatal("expected error when wifi_proxy_host/port are unset")
	}

	if _, err := store.UpdateDeviceWiFiProxy(ctx, dev.ID, "PROXY_1", "192.168.1.10", 18100, now); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetDeviceWiFiProxy(ctx, dev.ID, true); err != nil {
		t.Fatalf("enable SetDeviceWiFiProxy: %v", err)
	}
	if _, err := svc.SetDeviceWiFiProxy(ctx, dev.ID, false); err != nil {
		t.Fatalf("disable SetDeviceWiFiProxy: %v", err)
	}
	if len(calls) != 2 {
		t.Fatalf("got %d execute calls, want 2", len(calls))
	}
	if calls[0]["action"] != "set_proxy" || calls[0]["host_port"] != "192.168.1.10:18100" || calls[0]["serial"] != "SER99" {
		t.Errorf("unexpected set_proxy payload: %+v", calls[0])
	}
	if calls[1]["action"] != "clear_proxy" || calls[1]["serial"] != "SER99" {
		t.Errorf("unexpected clear_proxy payload: %+v", calls[1])
	}

	claimed, err := store.ClaimDeviceBusy(ctx, dev.ID, now)
	if err != nil || !claimed {
		t.Fatalf("ClaimDeviceBusy: %v %v", claimed, err)
	}
	if _, err := svc.SetDeviceWiFiProxy(ctx, dev.ID, true); err == nil || !strings.Contains(err.Error(), "BUSY") {
		t.Fatalf("expected BUSY error, got %v", err)
	}
	var gw *devices.Gateway
	if err := gw.Stop(); err != nil {
		t.Fatalf("nil Gateway.Stop: %v", err)
	}
	if _, err := devices.StartSingBox(ctx, "", filepath.Join(root, "missing.json")); err == nil {
		t.Fatal("expected error for empty sing-box binPath")
	}
}

func TestDoctorSingBoxSkipWarnAndOK(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	writeEnv := func(extra map[string]string) string {
		vals := map[string]string{
			"HARDWARE_DEVICE": "cuda", "LLM_PROVIDER": "ollama",
			"LLM_BASE_URL": "http://localhost:11434/v1", "LLM_MODEL": "qwen2.5:14b",
			"DISK_MIN_FREE_GB": "15", "JITTER_MIN_MINUTES": "-15", "JITTER_MAX_MINUTES": "25", "HTTP_ADDR": "127.0.0.1:8080",
		}
		for k, v := range extra {
			vals[k] = v
		}
		var b strings.Builder
		for k, v := range vals {
			b.WriteString(k + "=" + v + "\n")
		}
		p := filepath.Join(t.TempDir(), ".env")
		if err := os.WriteFile(p, []byte(b.String()), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	baseDeps := func() doctor.Deps {
		return doctor.Deps{
			LookPath:  func(file string) (string, error) { return `C:\tools\` + file + `.exe`, nil },
			HTTPGet:   func(context.Context, string) (int, error) { return 200, nil },
			FreeBytes: func(string) (uint64, error) { return 100 * 1024 * 1024 * 1024, nil },
			Now:       func() time.Time { return now },
			Run: func(_ context.Context, name string, _ ...string) (string, error) {
				if name == "yt-dlp" {
					return now.AddDate(0, 0, -5).Format("2006.01.02"), nil
				}
				if name == "nvidia-smi" {
					return "NVIDIA GeForce RTX 5070, 12227 MiB, 572.16", nil
				}
				if name == "sing-box" {
					return "sing-box version 1.10.2\nEnvironment: go1.23", nil
				}
				return name + " 1.0.0", nil
			},
		}
	}
	findSingBox := func(checks []doctor.Check) doctor.Check {
		for _, c := range checks {
			if c.Name == "singbox" {
				return c
			}
		}
		t.Fatalf("singbox check missing in %+v", checks)
		return doctor.Check{}
	}

	t.Run("missing sing-box yields SKIP", func(t *testing.T) {
		deps := baseDeps()
		origLook := deps.LookPath
		deps.LookPath = func(file string) (string, error) {
			if file == "sing-box" {
				return "", errors.New("not found")
			}
			return origLook(file)
		}
		checks := doctor.Run(context.Background(), deps, t.TempDir(), writeEnv(nil))
		if doctor.HasFailures(checks) {
			t.Fatalf("missing sing-box must not fail doctor: %+v", checks)
		}
		if c := findSingBox(checks); c.Status != doctor.StatusSKIP || c.Required {
			t.Errorf("got %+v, want non-required SKIP", c)
		}
	})

	t.Run("missing configured SINGBOX_PATH warns", func(t *testing.T) {
		deps := baseDeps()
		origLook := deps.LookPath
		deps.LookPath = func(file string) (string, error) {
			if strings.Contains(file, "missing-singbox") {
				return "", errors.New("not found")
			}
			return origLook(file)
		}
		checks := doctor.Run(context.Background(), deps, t.TempDir(), writeEnv(map[string]string{"SINGBOX_PATH": `C:\missing-singbox\sing-box.exe`}))
		if c := findSingBox(checks); c.Status != doctor.StatusWARN {
			t.Errorf("got %+v, want WARN", c)
		}
	})

	t.Run("installed sing-box yields OK with first line", func(t *testing.T) {
		checks := doctor.Run(context.Background(), baseDeps(), t.TempDir(), writeEnv(nil))
		if c := findSingBox(checks); c.Status != doctor.StatusOK || !strings.Contains(c.Detail, "1.10.2") || strings.Contains(c.Detail, "Environment") {
			t.Errorf("got %+v, want OK with first line", c)
		}
	})
}
