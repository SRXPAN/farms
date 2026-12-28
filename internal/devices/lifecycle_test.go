package devices_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/devices"
	"farms/internal/orchestrator"
	"farms/migrations"
)

func createBundledStub(t *testing.T, root, subdir, name string) string {
	t.Helper()
	dir := filepath.Join(root, "tools", subdir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" && filepath.Ext(name) == "" {
		name += ".exe"
	}
	full := filepath.Join(dir, name)
	if err := os.WriteFile(full, []byte("stub"), 0o755); err != nil {
		t.Fatal(err)
	}
	return full
}

func openLifecycleStore(t *testing.T, root string) *db.Store {
	t.Helper()
	store, err := db.Open(filepath.Join(root, "data", "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := store.MigrateFS(context.Background(), migrations.FS); err != nil {
		t.Fatal(err)
	}
	return store
}

func TestDeviceLifecycleScanScreenDumpCancelAndReconnect(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	store := openLifecycleStore(t, root)
	now := time.Date(2026, 12, 25, 14, 0, 0, 0, time.UTC)

	adbStub := createBundledStub(t, root, "platform-tools", "adb")
	scrcpyStub := createBundledStub(t, root, "scrcpy", "scrcpy")

	var scanResult []map[string]any
	var commitCalled bool
	var cancelBeforeCommit bool
	shotPath := filepath.Join(root, "logs", "devices", "SER_LIFE_1.png")
	xmlPath := filepath.Join(root, "logs", "devices", "SER_LIFE_1.xml")

	svc := devices.Service{
		Root:   root,
		Store:  store,
		Config: config.Config{Extras: map[string]string{"ALLOW_EXPERIMENTAL_ADB": "true"}},
		Pools:  orchestrator.NewPools(1, 2, 2),
		Now:    func() time.Time { return now },
		Execute: func(execCtx context.Context, _ string, adbBin string, _ []orchestrator.LockKey, beforePublish func(context.Context) error, _ string, payload map[string]any) (map[string]any, error) {
			if adbBin != adbStub {
				t.Errorf("expected bundled adb %q, got %q", adbStub, adbBin)
			}
			switch payload["action"] {
			case "scan":
				return map[string]any{"devices": scanResult}, nil
			case "dump_ui":
				return map[string]any{
					"screenshot":    shotPath,
					"xml_path":      xmlPath,
					"battery_pct":   float64(79),
					"temperature_c": float64(31.2),
				}, nil
			case "publish":
				if cancelBeforeCommit {
					return map[string]any{"status": "OFFLINE", "reason": "cancelled before send"}, context.Canceled
				}
				if beforePublish != nil {
					if err := beforePublish(execCtx); err != nil {
						return nil, err
					}
					commitCalled = true
				}
				return map[string]any{"status": "PUBLISHED", "published_url": "https://tiktok.com/@life/video/1"}, nil
			}
			return nil, nil
		},
	}

	// 1. Scan -> screen command validation -> dump_ui
	scanResult = []map[string]any{
		{"serial": "SER_LIFE_1", "state": "device", "model": "Pixel_8", "android_version": "15", "battery_pct": 85, "temperature_c": 30.5},
	}
	scanned, err := svc.Scan(ctx)
	if err != nil || len(scanned) != 1 || scanned[0].Serial != "SER_LIFE_1" || scanned[0].Status != "ONLINE" {
		t.Fatalf("Scan: %+v err=%v", scanned, err)
	}
	origID := scanned[0].ID

	cmd, err := devices.BuildScrcpyCommand(root, svc.Config, "SER_LIFE_1")
	if err != nil {
		t.Fatalf("BuildScrcpyCommand: %v", err)
	}
	if cmd.Path != scrcpyStub || !reflect.DeepEqual(cmd.Args, []string{scrcpyStub, "-s", "SER_LIFE_1"}) {
		t.Fatalf("unexpected scrcpy command: path=%q args=%v (want %q)", cmd.Path, cmd.Args, scrcpyStub)
	}
	for _, bad := range []string{"", "   ", "-s", "--tcpip=1.2.3.4", "bad;serial", "../escape"} {
		if _, err := devices.BuildScrcpyCommand(root, svc.Config, bad); err == nil {
			t.Errorf("expected BuildScrcpyCommand to reject serial %q", bad)
		}
	}

	dump, err := svc.DumpUI(ctx, "SER_LIFE_1")
	if err != nil || dump.DeviceID != origID || dump.Screenshot != shotPath || dump.XMLPath != xmlPath {
		t.Fatalf("DumpUI: %+v err=%v", dump, err)
	}

	// Enrich device state so we can verify persistence across USB disconnect -> reconnect.
	if _, err := store.UpdateDeviceMeta(ctx, origID, db.DeviceMetaUpdate{
		Label: "Phone-EU-1", GeoTag: "DE-BER", ProfileOverride: "pixel_8.json",
	}, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}

	// 2. Clean cancellation before send leaves zero pending side effects.
	b, err := store.CreateBrand(ctx, db.Brand{
		Slug: "life", Name: "Life", Niche: "tech", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC",
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	acc, err := store.CreateAccount(ctx, db.PlatformAccount{
		BrandID: b.ID, Platform: "tiktok", Handle: "@life", MaxPostsPerDay: 2,
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	src, _, _ := store.AddOrGetSource(ctx, "https://youtu.be/life1234567", now)
	clip, _, _ := store.CreateOrGetClip(ctx, db.SourceClip{SourceID: src.ID, StartMs: 0, EndMs: 20000, RecipeID: "long_talking_basic"}, now)
	v, _, _ := store.CreateOrGetVariant(ctx, db.Variant{ClipID: clip.ID, BrandID: b.ID, RecipeID: "long_talking_basic", Language: "en-US"}, now)
	pub, _, err := store.CreateOrGetPublication(ctx, db.Publication{
		VariantID: v.ID, AccountID: acc.ID, Platform: "tiktok", ScheduledAt: db.FormatTime(now),
	}, now)
	if err != nil {
		t.Fatal(err)
	}

	cancelBeforeCommit = true
	pubCtx, cancel := context.WithCancel(ctx)
	cancel() // Cancel before send starts.
	out, pubErr := svc.Publish(pubCtx, devices.PublishRequest{
		PublicationID: pub.ID,
		AccountID:     acc.ID,
		AccountHandle: "@life",
		DeviceID:      origID,
		Platform:      "tiktok",
		AppPackage:    "com.zhiliaoapp.musically",
		Visibility:    "private",
		VideoPath:     "video.mp4",
		Title:         "cancelled",
		Commit: func(context.Context) error {
			commitCalled = true
			return nil
		},
	})
	if pubErr == nil || commitCalled || out.State == "PUBLISHED" {
		t.Fatalf("expected clean cancellation before send: out=%+v err=%v commit=%v", out, pubErr, commitCalled)
	}
	devAfterCancel, err := store.GetDevice(ctx, origID)
	if err != nil || devAfterCancel.Status != "ONLINE" {
		t.Fatalf("device stuck after cancel: %+v err=%v", devAfterCancel, err)
	}
	var pubStatus string
	var commitPt int
	if err := store.Reader().QueryRow(`SELECT status, commit_point_reached FROM publications WHERE id=?`, pub.ID).Scan(&pubStatus, &commitPt); err != nil {
		t.Fatal(err)
	}
	if pubStatus != "SCHEDULED" || commitPt != 0 {
		t.Fatalf("unexpected side effect after pre-send cancel: status=%s commit=%d", pubStatus, commitPt)
	}

	// Also verify cancellation inside Execute before commit point does not leave BUSY/commit side effects.
	out2, err2 := svc.Publish(ctx, devices.PublishRequest{
		PublicationID: pub.ID,
		AccountID:     acc.ID,
		AccountHandle: "@life",
		DeviceID:      origID,
		Platform:      "tiktok",
		AppPackage:    "com.zhiliaoapp.musically",
		Visibility:    "private",
		VideoPath:     "video.mp4",
		Title:         "cancelled-mid-preflight",
		Commit: func(context.Context) error {
			commitCalled = true
			return errors.New("must not reach commit")
		},
	})
	if err2 == nil || out2.RetryAfter <= 0 || commitCalled {
		t.Fatalf("expected deferred retry without commit: out=%+v err=%v commit=%v", out2, err2, commitCalled)
	}
	devAfterMid, _ := store.GetDevice(ctx, origID)
	if devAfterMid.Status != "OFFLINE" {
		t.Fatalf("expected OFFLINE after simulated disconnect cancel, got %s", devAfterMid.Status)
	}

	// 3. USB disconnect -> reconnect re-identification by serial without losing state.
	scanResult = nil
	if _, err := svc.Scan(ctx); err != nil {
		t.Fatalf("disconnect Scan: %v", err)
	}
	devOff, err := store.GetDevice(ctx, "SER_LIFE_1")
	if err != nil {
		t.Fatalf("GetDevice after disconnect: %v", err)
	}
	if devOff.ID != origID || devOff.Status != "OFFLINE" || devOff.Label != "Phone-EU-1" ||
		devOff.GeoTag != "DE-BER" || devOff.ProfileOverride != "pixel_8.json" || devOff.LastScreenshot != shotPath {
		t.Fatalf("disconnect lost device identity/state: %+v", devOff)
	}

	// Reconnect on a different enumeration order alongside another phone.
	scanResult = []map[string]any{
		{"serial": "SER_OTHER_2", "state": "device", "model": "Galaxy_A54", "android_version": "14", "battery_pct": 60},
		{"serial": "SER_LIFE_1", "state": "device", "model": "Pixel_8", "android_version": "15", "battery_pct": 91, "temperature_c": 29.8},
	}
	reconnected, err := svc.Scan(ctx)
	if err != nil || len(reconnected) != 2 {
		t.Fatalf("reconnect Scan: %+v err=%v", reconnected, err)
	}
	devBack, err := store.GetDevice(ctx, "SER_LIFE_1")
	if err != nil {
		t.Fatal(err)
	}
	if devBack.ID != origID || devBack.Status != "ONLINE" || devBack.Label != "Phone-EU-1" ||
		devBack.GeoTag != "DE-BER" || devBack.ProfileOverride != "pixel_8.json" ||
		devBack.LastScreenshot != shotPath || devBack.BatteryPct == nil || *devBack.BatteryPct != 91 {
		t.Fatalf("reconnect failed to preserve identity/state: %+v", devBack)
	}
}

func TestBuildScrcpyCommandMissingBinaryHint(t *testing.T) {
	t.Setenv("PATH", "")
	_, err := devices.BuildScrcpyCommand(t.TempDir(), config.Config{}, "SER123")
	if err == nil {
		t.Fatal("expected error when scrcpy is missing")
	}
	msg := err.Error()
	if !strings.Contains(msg, "Компоненти і TTS") || !strings.Contains(msg, "install_android_tools.ps1") {
		t.Fatalf("expected actionable error hint, got %q", msg)
	}
}
