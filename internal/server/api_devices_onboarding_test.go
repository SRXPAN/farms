package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"farms/internal/db"
)

func TestOnboardingHTTPAndRegionalDay(t *testing.T) {
	srv, store, _ := newTestServer(t)
	ctx := context.Background()
	now := time.Date(2026, 1, 7, 23, 30, 0, 0, time.UTC)
	devs, err := store.UpsertScannedDevices(ctx, []db.ScannedDevice{{Serial: "SER_7", State: "device", Model: "Pixel 8"}}, now)
	if err != nil || len(devs) != 1 {
		t.Fatal(err)
	}
	id := devs[0].ID
	base := "/api/devices/" + id + "/"
	h := srv.Handler()
	call := func(method, path string, body any, code int) string {
		rec := do(t, h, method, path, body, nil)
		if rec.Code != code {
			t.Fatalf("%s %s got %d: %s", method, path, rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	payload := map[string]any{}
	if raw := call("GET", base+"onboarding", nil, 200); !strings.Contains(raw, `"warmup_target_days":3`) {
		t.Fatal(raw)
	}
	if raw := call("GET", "/api/devices/apks", nil, 200); strings.Count(raw, ".apk") != 4 {
		t.Fatal(raw)
	}
	if rec := do(t, h, "POST", base+"provision", payload, func(r *http.Request) { r.Header.Del("X-Factory-UI") }); rec.Code != 403 {
		t.Fatal("csrf", rec.Code)
	}
	call("POST", base+"confirm-login", payload, 400)
	call("POST", base+"provision", map[string]string{"region": "JP"}, 400)
	call("PUT", base+"warmup-target", map[string]int{"warmup_target_days": 0}, 400)
	call("PUT", base+"warmup-target", map[string]int{"warmup_target_days": 2}, 200)
	claim := func() {
		ok, err := store.ClaimDeviceBusy(ctx, id, now)
		if err != nil || !ok {
			t.Fatalf("claim %t %v", ok, err)
		}
	}
	release := func() {
		if err := store.ReleaseDeviceFromBusy(ctx, id, "ONLINE", "", "", nil, nil, now); err != nil {
			t.Fatal(err)
		}
	}
	claim()
	if err = store.BeginProvision(ctx, id, "US", "PROXY_US_1", "127.0.0.1", 18100, now); err != nil {
		t.Fatal(err)
	}
	if _, err = store.UpdateDeviceWiFiProxy(ctx, id, "PROXY_US_2", "127.0.0.1", 18101, now); err == nil {
		t.Fatal("proxy changed while busy")
	}
	if _, err = store.UpdateDeviceMeta(ctx, id, db.DeviceMetaUpdate{GeoTag: "FR"}, now); err == nil {
		t.Fatal("region changed while busy")
	}
	if err = store.RecordProvision(ctx, id, "awaiting_login", "pixel_8.json", []db.ProvisionCheck{{Key: "exit", Status: "ok"}}, now); err != nil {
		t.Fatal(err)
	}
	release()
	call("POST", base+"confirm-login", payload, 200)
	call("POST", base+"confirm-login", payload, 400)
	claim()
	var wg sync.WaitGroup
	var credits atomic.Int32
	for i := range 5 {
		wg.Add(1)
		go func(offset int) {
			defer wg.Done()
			// Different UTC dates but the same New York evening.
			if store.CompleteWarmup(ctx, id, now.Add(time.Duration(offset)*time.Hour)) == nil {
				credits.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if credits.Load() != 1 {
		t.Fatal("double credit", credits.Load())
	}
	if err = store.CompleteWarmup(ctx, id, now.Add(24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	release()
	raw := call("GET", base+"onboarding", nil, 200)
	if !strings.Contains(raw, `"onboarding_stage":"ready"`) {
		t.Fatal(raw)
	}
	if _, err = store.UpdateDeviceWiFiProxy(ctx, id, "PROXY_US_2", "127.0.0.1", 18101, now); err != nil {
		t.Fatal(err)
	}
	o, err := store.Onboarding(ctx, id)
	if err != nil || o.Stage != "detected" || o.Confirmed || o.Done != 0 || o.Profile != "" {
		t.Fatalf("stale route %#v %v", o, err)
	}
}

func TestAutonomyToggleContract(t *testing.T) {
	s, call, _, _ := workbench(t)
	ctx := context.Background()
	brands, err := s.opts.Store.ListBrands(ctx)
	if err != nil || len(brands) == 0 {
		t.Fatal(err)
	}
	id := brands[0].ID
	var f db.BrandFeed
	if err = json.Unmarshal([]byte(call("POST", "/api/feeds", map[string]any{"brand_id": id, "provider": "gamerpower"}, 201)), &f); err != nil {
		t.Fatal(err)
	}
	path := "/api/brands/" + id + "/qc-retry"
	call("PUT", path, map[string]any{}, 400)
	for _, enabled := range []bool{false, true, false} {
		call("PUT", path, map[string]bool{"enabled": enabled}, 200)
		call("PUT", "/api/feeds/"+f.ID+"/autopilot", map[string]bool{"enabled": enabled}, 200)
		var out struct {
			Enabled *bool `json:"enabled"`
		}
		if err = json.Unmarshal([]byte(call("GET", path, nil, 200)), &out); err != nil || out.Enabled == nil || *out.Enabled != enabled {
			t.Fatal("qc", err)
		}
		feeds, err := s.opts.Store.ListBrandFeeds(ctx)
		if err != nil || len(feeds) != 1 || feeds[0].AutoAutopilot != enabled {
			t.Fatalf("feeds %+v %v", feeds, err)
		}
	}
}
