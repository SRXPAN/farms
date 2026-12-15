package db_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"farms/internal/db"
	"farms/migrations"
)

func TestDevicesLifecycleAndBindings(t *testing.T) {
	ctx := context.Background()
	store, err := db.Open(filepath.Join(t.TempDir(), "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.MigrateFS(ctx, migrations.FS); err != nil {
		t.Fatal(err)
	}

	t0 := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	bat := 82
	temp := 34.5
	devs, err := store.UpsertScannedDevices(ctx, []db.ScannedDevice{
		{Serial: "R58M123456A", State: "device", Model: "Pixel_7", AndroidVersion: "14", BatteryPct: &bat, TemperatureC: &temp},
		{Serial: "EMULATOR5554", State: "unauthorized", Model: "Android_SDK"},
	}, t0)
	if err != nil {
		t.Fatal(err)
	}
	if len(devs) != 2 {
		t.Fatalf("devices=%d, want 2", len(devs))
	}
	pix, err := store.GetDevice(ctx, "R58M123456A")
	if err != nil || pix.Status != "ONLINE" || pix.BatteryPct == nil || *pix.BatteryPct != 82 {
		t.Fatalf("GetDevice: %+v, err=%v", pix, err)
	}
	emu, err := store.GetDevice(ctx, "EMULATOR5554")
	if err != nil || emu.Status != "OFFLINE" {
		t.Fatalf("unauthorized device: %+v, err=%v", emu, err)
	}

	if _, err := store.UpdateDeviceMeta(ctx, pix.ID, db.DeviceMetaUpdate{
		Label: "Pixel-US-1", GeoTag: "US-NY", Status: "PAUSED",
	}, t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	// Rescan keeps operator PAUSED status and marks absent ONLINE devices OFFLINE.
	if _, err := store.UpsertScannedDevices(ctx, []db.ScannedDevice{
		{Serial: "R58M123456A", State: "device", Model: "Pixel_7", AndroidVersion: "14"},
	}, t0.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	pix, _ = store.GetDevice(ctx, pix.ID)
	if pix.Status != "PAUSED" || pix.Label != "Pixel-US-1" || pix.GeoTag != "US-NY" {
		t.Fatalf("rescan clobbered paused metadata: %+v", pix)
	}
	if _, err := store.UpdateDeviceMeta(ctx, pix.ID, db.DeviceMetaUpdate{
		Label: "Pixel-US-1", GeoTag: "US-NY", Status: "ONLINE",
	}, t0.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}

	b, err := store.CreateBrand(ctx, db.Brand{Slug: "us1", Name: "US One", Niche: "tech", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC"}, t0)
	if err != nil {
		t.Fatal(err)
	}
	acc, err := store.CreateAccount(ctx, db.PlatformAccount{BrandID: b.ID, Platform: "tiktok", Handle: "@us1", MaxPostsPerDay: 2}, t0)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.ConfigurePublisher(ctx, acc.ID, db.PublisherSettings{
		Mode:       "adb_android",
		DeviceID:   pix.ID,
		Visibility: "draft",
	}); err != nil {
		t.Fatalf("ConfigurePublisher adb_android: %v", err)
	}
	pa, err := store.PublisherAccount(ctx, acc.ID)
	if err != nil || pa.Mode != "adb_android" || pa.DeviceID != pix.ID || pa.AppPackage != "com.zhiliaoapp.musically" {
		t.Fatalf("PublisherAccount: %+v, err=%v", pa, err)
	}

	src, _, _ := store.AddOrGetSource(ctx, "https://youtu.be/abc123def45", t0)
	clip, _, _ := store.CreateOrGetClip(ctx, db.SourceClip{SourceID: src.ID, StartMs: 0, EndMs: 25000, RecipeID: "long_talking_basic"}, t0)
	v, _, _ := store.CreateOrGetVariant(ctx, db.Variant{ClipID: clip.ID, BrandID: b.ID, RecipeID: "long_talking_basic", Language: "en-US"}, t0)
	pub, _, err := store.CreateOrGetPublication(ctx, db.Publication{
		VariantID: v.ID, AccountID: acc.ID, Platform: "tiktok", ScheduledAt: db.FormatTime(t0),
	}, t0)
	if err != nil {
		t.Fatal(err)
	}

	outboxRows, err := store.ListOutboxPublications(ctx, "")
	if err != nil || len(outboxRows) != 0 {
		t.Fatalf("adb_android leaked into outbox: %+v, err=%v", outboxRows, err)
	}
	androidRows, err := store.ListAndroidPublications(ctx, "SCHEDULED")
	if err != nil || len(androidRows) != 1 || androidRows[0].ID != pub.ID {
		t.Fatalf("ListAndroidPublications: %+v, err=%v", androidRows, err)
	}

	// CAS exclusivity on device BUSY
	ok1, err := store.ClaimDeviceBusy(ctx, pix.ID, t0)
	ok2, err2 := store.ClaimDeviceBusy(ctx, pix.ID, t0)
	if err != nil || err2 != nil || !ok1 || ok2 {
		t.Fatalf("ClaimDeviceBusy CAS failed: ok1=%v ok2=%v errs=%v/%v", ok1, ok2, err, err2)
	}

	// Crash recovery while PUBLISHING must mark publication, account, and device ACTION_REQUIRED.
	claimed, err := store.ClaimJob(ctx, db.TablePublications, pub.ID, "SCHEDULED", "PUBLISHING", "boot-1", t0)
	if err != nil || !claimed {
		t.Fatalf("ClaimJob: %v %v", claimed, err)
	}
	rep, err := store.RecoverStartup(ctx, "boot-2", t0.Add(4*time.Minute))
	if err != nil || rep.Check != 1 {
		t.Fatalf("RecoverStartup: %+v, err=%v", rep, err)
	}
	pix, _ = store.GetDevice(ctx, pix.ID)
	pa, _ = store.PublisherAccount(ctx, acc.ID)
	pubs, _ := store.ListAndroidPublications(ctx, "ACTION_REQUIRED")
	if pix.Status != "ACTION_REQUIRED" || pa.Session != "ACTION_REQUIRED" || len(pubs) != 1 {
		t.Fatalf("post-recovery mismatch: dev=%s sess=%s pubs=%d", pix.Status, pa.Session, len(pubs))
	}
}
