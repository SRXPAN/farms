package server

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/db"
	"farms/internal/orchestrator"
)

func TestDevicesAPIAndTelegramCommand(t *testing.T) {
	srv, store, root := newTestServer(t)
	ctx := context.Background()
	h := srv.Handler()

	// Empty state with missing tools renders hint cleanly.
	rec := do(t, h, "GET", "/api/devices", nil, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"devices":[]`) {
		t.Fatalf("GET /api/devices empty: code=%d body=%s", rec.Code, rec.Body.String())
	}

	shotFile := filepath.Join(root, "logs", "devices", "pix1.png")
	srv.devExec = func(_ context.Context, _ string, _ string, _ []orchestrator.LockKey, _ func(context.Context) error, _ string, payload map[string]any) (map[string]any, error) {
		switch payload["action"] {
		case "scan":
			return map[string]any{
				"devices": []map[string]any{
					{"serial": "PIX1", "state": "device", "model": "Pixel_7", "android_version": "14", "battery_pct": 85, "temperature_c": 34.2},
				},
			}, nil
		case "dump_ui":
			_ = os.MkdirAll(filepath.Dir(shotFile), 0o755)
			_ = os.WriteFile(shotFile, []byte("\x89PNG\r\n\x1a\nPNG"), 0o600)
			return map[string]any{"screenshot": shotFile, "xml_path": shotFile + ".xml", "battery_pct": 84.0, "temperature_c": 34.5}, nil
		}
		return nil, nil
	}

	// CSRF/Host guards protect new mutating routes.
	if r := do(t, h, "POST", "/api/devices/scan", nil, func(req *http.Request) { req.Header.Del("X-Factory-UI") }); r.Code != 403 {
		t.Fatalf("expected 403 without X-Factory-UI, got %d", r.Code)
	}

	rec = do(t, h, "POST", "/api/devices/scan", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("POST /api/devices/scan: code=%d body=%s", rec.Code, rec.Body.String())
	}
	var scanResp struct {
		Devices []db.AndroidDeviceView `json:"devices"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &scanResp); err != nil || len(scanResp.Devices) != 1 {
		t.Fatalf("scan decode: %s err=%v", rec.Body.String(), err)
	}
	devID := scanResp.Devices[0].ID

	rec = do(t, h, "PUT", "/api/devices/"+devID, db.DeviceMetaUpdate{
		Label: "Pixel-US-1", GeoTag: "US-NY", Status: "PAUSED",
	}, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Pixel-US-1") {
		t.Fatalf("PUT /api/devices/{id}: code=%d body=%s", rec.Code, rec.Body.String())
	}

	// Dump UI & serve safe PNG screenshot.
	rec = do(t, h, "POST", "/api/devices/"+devID+"/dump", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("POST /api/devices/{id}/dump: code=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = do(t, h, "GET", "/media/devices/"+devID, nil, nil)
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "image/png") {
		t.Fatalf("GET /media/devices/{id}: code=%d ctype=%s", rec.Code, rec.Header().Get("Content-Type"))
	}

	// Path outside logs/devices/ must be rejected.
	outside := filepath.Join(root, ".env")
	_, _ = store.Writer().Exec("UPDATE android_devices SET last_screenshot=? WHERE id=?", outside, devID)
	if r := do(t, h, "GET", "/media/devices/"+devID, nil, nil); r.Code != 404 {
		t.Fatalf("expected 404 for screenshot outside logs/devices, got %d", r.Code)
	}

	// Account binding to adb_android via /api/accounts/{id}/publisher
	now := time.Now()
	b, err := store.CreateBrand(ctx, db.Brand{Slug: "mob", Name: "Mobile", Niche: "tech", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC"}, now)
	if err != nil {
		t.Fatal(err)
	}
	acc, err := store.CreateAccount(ctx, db.PlatformAccount{BrandID: b.ID, Platform: "tiktok", Handle: "@mob"}, now)
	if err != nil {
		t.Fatal(err)
	}
	rec = do(t, h, "POST", "/api/accounts/"+acc.ID+"/publisher", db.PublisherSettings{
		Mode: "adb_android", DeviceID: devID, Visibility: "draft",
	}, nil)
	if rec.Code != 200 {
		t.Fatalf("configure adb_android account: code=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = do(t, h, "GET", "/api/devices", nil, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "@mob") {
		t.Fatalf("expected bound @mob in /api/devices: %s", rec.Body.String())
	}

	// Telegram /devices command
	reply := srv.command(ctx, "/devices", nil)
	if !strings.Contains(reply, "Pixel-US-1") || !strings.Contains(reply, "PAUSED") || !strings.Contains(reply, "84%") {
		t.Fatalf("unexpected /devices reply: %s", reply)
	}
}
