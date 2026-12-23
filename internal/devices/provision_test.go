package devices

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/orchestrator"
	"farms/migrations"
)

type fakeSetup struct {
	*Service
	ids             []string
	now             time.Time
	calls, exits    int
	fail, exitError bool
}

func setupFixture(t *testing.T) *fakeSetup {
	t.Helper()
	root := t.TempDir()
	ctx := t.Context()
	st, err := db.Open(filepath.Join(root, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err = st.MigrateFS(ctx, migrations.FS); err != nil {
		t.Fatal(err)
	}
	f := &fakeSetup{Service: &Service{Store: st, Root: root, Config: config.Config{}}, now: time.Date(2026, 1, 1, 23, 30, 0, 0, time.UTC)}
	f.Now = func() time.Time { return f.now }
	t.Setenv("SINGBOX_BIND_HOST", "127.0.0.1")
	t.Setenv("SINGBOX_PORT_BASE", "18300")
	t.Setenv("ANDROID_MIN_BATTERY_PCT", "15")
	t.Setenv("ANDROID_MAX_TEMP_C", "43")
	t.Setenv("PROXY_FAKE_A", "http://operator:secret@proxy.invalid:8123")
	t.Setenv("PROXY_FAKE_B", "http://operator:secret@proxy.invalid:8124")
	devs, err := st.UpsertScannedDevices(ctx, []db.ScannedDevice{
		{Serial: "S1", State: "device", Model: "Pixel 8"},
		{Serial: "S2", State: "device", Model: "Pixel 8"},
	}, f.now)
	if err != nil || len(devs) != 2 {
		t.Fatalf("fixture %v %+v", err, devs)
	}
	for _, dev := range devs {
		f.ids = append(f.ids, dev.ID)
	}
	f.Execute = func(ctx context.Context, _, _ string, _ []orchestrator.LockKey, _ func(context.Context) error, _ string, payload map[string]any) (map[string]any, error) {
		f.calls++
		encoded, _ := json.Marshal(payload)
		if strings.Contains(string(encoded), "secret") || strings.Contains(string(encoded), "PROXY_") {
			t.Fatal("proxy credentials in payload")
		}
		dev, err := st.GetDevice(ctx, payload["serial"].(string))
		if err != nil || dev.Status != "BUSY" || payload["host_port"] != "127.0.0.1:"+strconv.Itoa(dev.WiFiProxyPort) || payload["timezone"] != "America/New_York" {
			t.Fatalf("missing claim or incorrect payload %v", payload)
		}
		checks := []db.ProvisionCheck{}
		keys := []string{"identity", "battery", "wifi_proxy", "route"}
		switch payload["action"] {
		case "provision":
			keys = append(keys, "ADBKeyboard", "TikTok", "YouTube", "Instagram", "brightness", "stay_on", "keyboard", "timezone", "location")
		case "warmup":
		default:
			t.Fatal("unexpected action")
		}
		for _, k := range keys {
			c := db.ProvisionCheck{Key: k, Status: "ok", Detail: "secret"}
			if k == "location" {
				c.Status = "skipped_oem"
			}
			if k == "TikTok" {
				c.Status = "warn"
				c.Detail = "missing"
			}
			if f.fail && k == "route" {
				c.Status = "fail"
			}
			checks = append(checks, c)
		}
		return map[string]any{"status": "OK", "battery_pct": 83.0, "temperature_c": 29.5, "checks": checks}, nil
	}
	return f
}

func (f *fakeSetup) probe(ctx context.Context, d db.AndroidDevice) (string, error) {
	f.exits++
	if f.exitError || d.GeoTag != "US" || d.Status != "BUSY" || d.WiFiProxyPort == 0 {
		return "", errors.New("secret")
	}
	return "10.0.1.1", nil
}

func (f *fakeSetup) start(t *testing.T, idx int, key string) error {
	return f.provision(t.Context(), f.ids[idx], "US", key, func() error { return nil }, f.probe)
}

func (f *fakeSetup) state(t *testing.T, idx int, stage string, days int) db.AndroidDevice {
	t.Helper()
	d, err := f.Store.GetDevice(t.Context(), f.ids[idx])
	if err != nil || d.Status != "ONLINE" {
		t.Fatalf("not released: %+v %v", d, err)
	}
	o, err := f.Store.Onboarding(t.Context(), d.ID)
	encoded, _ := json.Marshal(o.Report)
	if err != nil || o.Stage != stage || o.Done != days || strings.Contains(string(encoded)+d.LastError, "secret") || strings.Contains(string(encoded), "10.0.1.1") {
		t.Fatalf("unexpected state %+v %v", o, err)
	}
	return d
}

func TestProvisionWarmupRegionalDays(t *testing.T) {
	f := setupFixture(t)
	ctx, id := t.Context(), f.ids[0]
	if err := f.start(t, 0, "PROXY_FAKE_A"); err != nil {
		t.Fatal(err)
	}
	d := f.state(t, 0, "awaiting_login", 0)
	if d.BatteryPct == nil || *d.BatteryPct != 83 || f.exits != 1 {
		t.Fatal("missing telemetry or exit check")
	}
	warm := func() error { return f.warmup(ctx, id, f.probe) }
	if warm() == nil || f.calls != 1 {
		t.Fatal("warmup before manual login")
	}
	if err := f.Store.SetWarmupTarget(ctx, id, 2, f.now); err != nil {
		t.Fatal(err)
	}
	if err := f.Store.ConfirmLogin(ctx, id, f.now); err != nil {
		t.Fatal(err)
	}
	f.fail = true
	if warm() == nil {
		t.Fatal("accepted failed ADB check")
	}
	f.state(t, 0, "warming_up", 0)
	f.fail, f.exitError = false, true
	if warm() == nil {
		t.Fatal("accepted failed exit check")
	}
	f.state(t, 0, "warming_up", 0)
	f.exitError = false
	if err := warm(); err != nil {
		t.Fatal(err)
	}
	f.state(t, 0, "warming_up", 1)
	f.now = f.now.Add(time.Hour) // UTC changes date, New York does not.
	if err := warm(); err != nil || f.calls != 4 {
		t.Fatalf("repeated local day %v, %d calls", err, f.calls)
	}
	f.state(t, 0, "warming_up", 1)
	f.now = f.now.Add(5 * time.Hour)
	if err := warm(); err != nil {
		t.Fatal(err)
	}
	f.state(t, 0, "ready", 2)
	if f.exits != 4 {
		t.Fatalf("expected 4 exit checks, got %d", f.exits)
	}
}

func TestProvisionValidationAndRoutes(t *testing.T) {
	f := setupFixture(t)
	ctx, id := t.Context(), f.ids[0]
	if f.Provision(ctx, id, "PL", "PROXY_FAKE_A", nil) == nil || f.Provision(ctx, id, "US", "http://secret", nil) == nil {
		t.Fatal("expected invalid route rejection")
	}
	if ok, err := f.Store.ClaimDeviceBusy(ctx, id, f.now); !ok || err != nil {
		t.Fatal(err)
	}
	if f.start(t, 0, "PROXY_FAKE_A") == nil || f.calls > 0 {
		t.Fatal("claimed busy device")
	}
	if err := f.Store.ReleaseDeviceFromBusy(ctx, id, "ONLINE", "", "", nil, nil, f.now); err != nil {
		t.Fatal(err)
	}
	if err := f.start(t, 0, "PROXY_FAKE_A"); err != nil {
		t.Fatal(err)
	}
	if f.start(t, 1, "PROXY_FAKE_A") == nil {
		t.Fatal("duplicate key")
	}
	if err := f.start(t, 1, "PROXY_FAKE_B"); err != nil {
		t.Fatal(err)
	}
	a := f.state(t, 0, "awaiting_login", 0)
	b := f.state(t, 1, "awaiting_login", 0)
	if a.WiFiProxyPort == b.WiFiProxyPort || a.WiFiProxyPort < 18300 {
		t.Fatal("ports not unique")
	}
	if err := f.start(t, 0, "PROXY_FAKE_A"); err != nil {
		t.Fatal(err)
	}
	if d := f.state(t, 0, "awaiting_login", 0); d.WiFiProxyPort != a.WiFiProxyPort {
		t.Fatal("port changed")
	}
}

func TestProvisionBusyPortAndFailedGateway(t *testing.T) {
	f := setupFixture(t)
	var listener net.Listener
	for candidate := 18400; candidate < 18500; candidate++ {
		if ln, err := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(candidate)); err == nil {
			listener = ln
			break
		}
	}
	if listener == nil {
		t.Fatal("no free loopback ports for test")
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	t.Setenv("SINGBOX_PORT_BASE", strconv.Itoa(port))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err := f.Provision(ctx, f.ids[0], "US", "PROXY_FAKE_A", func() error { cancel(); return errors.New("secret") })
	if err == nil || strings.Contains(err.Error(), "secret") || f.calls > 0 {
		t.Fatal("gateway failure leaked or ignored")
	}
	d := f.state(t, 0, "detected", 0)
	o, _ := f.Store.Onboarding(t.Context(), d.ID)
	if d.WiFiProxyPort <= port || len(o.Report) != 1 || o.Report[0].Status != "fail" {
		t.Fatalf("bad route/report %+v", o)
	}
	f.exitError = true
	if f.start(t, 0, "PROXY_FAKE_A") == nil {
		t.Fatal("missing GEO rejection")
	}
	f.state(t, 0, "provisioned", 0)
	if f.Store.ConfirmLogin(t.Context(), f.ids[0], f.now) == nil {
		t.Fatal("accepted login without verified exit")
	}
}

func TestProvisionFiles(t *testing.T) {
	root := t.TempDir()
	for path, body := range map[string]string{
		"tools/apks/TikTok.apk":                "fixture",
		"config/android_profiles/pixel_8.json": `{"platform":"youtube","app_package":"com.google.android.youtube","steps":[{"action":"wake_device"}]}`,
		"config/android_profiles/empty.json":   `{"account":"secret"}`,
	} {
		file := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	files := LocalAPKs(root)
	if len(files) != 4 || files[0].Present || !files[1].Present || files[1].File != "TikTok.apk" {
		t.Fatalf("inventory %+v", files)
	}
	if ModelProfile(root, "Pixel 8") != "pixel_8.json" || ModelProfile(root, "empty") != "" || ModelProfile(root, "../../") != "" {
		t.Fatal("model profile matching failed")
	}
	if !matchesProfile(root, "pixel_8.json", "youtube", "com.google.android.youtube") ||
		matchesProfile(root, "pixel_8.json", "tiktok", "com.zhiliaoapp.musically") ||
		matchesProfile(root, "pixel_8.json", "youtube", "wrong.package") {
		t.Fatal("profile applied outside calibrated app")
	}
}
