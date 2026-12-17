package publisher

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/orchestrator"
	"farms/migrations"
)

func androidFixture(t *testing.T, platform string) (Service, string, string, string) {
	t.Helper()
	ctx := context.Background()
	root := t.TempDir()
	s, err := db.Open(filepath.Join(root, "data", "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if err = s.MigrateFS(ctx, migrations.FS); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	old := now.AddDate(0, 0, -5)
	bat := 80
	temp := 33.0
	devs, err := s.UpsertScannedDevices(ctx, []db.ScannedDevice{
		{Serial: "PIX123", State: "device", Model: "Pixel_7", AndroidVersion: "14", BatteryPct: &bat, TemperatureC: &temp},
	}, old)
	if err != nil {
		t.Fatal(err)
	}
	devID := devs[0].ID

	b, err := s.CreateBrand(ctx, db.Brand{Slug: "mob", Name: "Mobile", Niche: "tech", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC"}, old)
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.CreateAccount(ctx, db.PlatformAccount{BrandID: b.ID, Platform: platform, Handle: "@mob", MaxPostsPerDay: 2}, old)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.ConfigurePublisher(ctx, a.ID, db.PublisherSettings{
		Mode:       "adb_android",
		DeviceID:   devID,
		Visibility: "public",
	}); err != nil {
		t.Fatal(err)
	}
	src, _, _ := s.AddOrGetSource(ctx, "https://youtu.be/xyz123abc99", old)
	clip, _, _ := s.CreateOrGetClip(ctx, db.SourceClip{SourceID: src.ID, StartMs: 0, EndMs: 25000, RecipeID: "r"}, old)
	v, _, _ := s.CreateOrGetVariant(ctx, db.Variant{ClipID: clip.ID, BrandID: b.ID, RecipeID: "r", Language: "en-US"}, old)
	pub, _, err := s.CreateOrGetPublication(ctx, db.Publication{
		VariantID: v.ID, AccountID: a.ID, Platform: platform, CaptionText: "Fresh video", ScheduledAt: db.FormatTime(old),
	}, old)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "temp")
	if err = os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "video.mp4"), []byte("video"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Writer().Exec("UPDATE variants SET status='READY',video_path='temp/video.mp4' WHERE id=?", v.ID); err != nil {
		t.Fatal(err)
	}
	return Service{
		Root:     root,
		Store:    s,
		LockPath: filepath.Join(root, "data", "factory.lock"),
		Config:   config.Config{DiskMinFreeGB: 1, Extras: map[string]string{"ALLOW_EXPERIMENTAL_ADB": "true"}},
		now:      func() time.Time { return now },
	}, a.ID, pub.ID, devID
}

func TestADBFailsClosed(t *testing.T) {
	svc, id, _, _ := androidFixture(t, "instagram")
	svc.Config.Extras = nil
	t.Setenv("ALLOW_EXPERIMENTAL_ADB", "")
	svc.executeADB = func(context.Context, string, string, []orchestrator.LockKey, func(context.Context) error, string, map[string]any) (map[string]any, error) {
		t.Fatal("ADB executed without opt-in")
		return nil, nil
	}
	r, err := svc.Run(context.Background(), Options{Account: id})
	if err != nil || r.Blocked != 1 || r.Due != 0 {
		t.Fatal(r, err)
	}
}

func TestRouterDispatchesADBAndroid(t *testing.T) {
	ctx := context.Background()
	svc, accID, pubID, devID := androidFixture(t, "instagram")
	bot := &spy{}
	svc.Bot = bot
	var gotPkg string
	svc.executeADB = func(ctx context.Context, _ string, _ string, _ []orchestrator.LockKey, beforePublish func(context.Context) error, jobID string, payload map[string]any) (map[string]any, error) {
		gotPkg, _ = payload["app_package"].(string)
		if err := beforePublish(ctx); err != nil {
			return nil, err
		}
		return map[string]any{"status": "PUBLISHED", "published_url": "https://instagram.com/reel/demo", "battery_pct": 78.0, "temperature_c": 34.0}, nil
	}

	rep, err := svc.Run(ctx, Options{Account: accID, DryRun: true})
	if err != nil || rep.Due != 1 {
		t.Fatalf("DryRun: %+v, err=%v", rep, err)
	}
	rep, err = svc.Run(ctx, Options{Account: accID})
	if err != nil || rep.Published != 1 || gotPkg != "com.instagram.android" {
		t.Fatalf("Run: %+v, pkg=%q, err=%v", rep, gotPkg, err)
	}
	pubs, _ := svc.Store.ListAndroidPublications(ctx, "PUBLISHED")
	dev, _ := svc.Store.GetDevice(ctx, devID)
	if len(pubs) != 1 || pubs[0].ID != pubID || pubs[0].CommitPointReached != 1 || dev.Status != "ONLINE" {
		t.Fatalf("post-publish state: pubs=%+v dev=%+v", pubs, dev)
	}
}

func TestRouterADBHardwarePauseAndBreaker(t *testing.T) {
	ctx := context.Background()
	svc, accID, pubID, devID := androidFixture(t, "tiktok")
	bot := &spy{}
	svc.Bot = bot
	svc.executeADB = func(_ context.Context, _ string, _ string, _ []orchestrator.LockKey, _ func(context.Context) error, _ string, _ map[string]any) (map[string]any, error) {
		return map[string]any{"status": "HARDWARE_PAUSED", "battery_pct": 10.0, "temperature_c": 36.0, "reason": "Низький заряд 10%"}, context.DeadlineExceeded
	}
	rep, err := svc.Run(ctx, Options{Account: accID})
	if err == nil || rep.Blocked != 1 {
		t.Fatalf("expected hardware pause block: %+v err=%v", rep, err)
	}
	pubs, _ := svc.Store.ListAndroidPublications(ctx, "SCHEDULED")
	dev, _ := svc.Store.GetDevice(ctx, devID)
	if len(pubs) != 1 || pubs[0].ID != pubID || pubs[0].NextRetryAt == nil || dev.Status != "ONLINE" || *dev.BatteryPct != 10 {
		t.Fatalf("expected SCHEDULED rollback + stabilization next_retry_at + telemetry update: pubs=%+v dev=%+v", pubs, dev)
	}

	// Immediate retry during 20m stabilization window must stay deferred.
	if rep2, err2 := svc.Run(ctx, Options{Account: accID}); err2 != nil || rep2.Blocked != 1 {
		t.Fatalf("expected hardware stabilization deferral: rep=%+v err=%v", rep2, err2)
	}

	// Advance clock past stabilization cooldown -> Circuit Breaker on unexpected UI.
	baseNow := svc.now()
	svc.now = func() time.Time { return baseNow.Add(25 * time.Minute) }
	shotPath := filepath.Join(svc.Root, "logs", "devices", "PIX123_err.png")
	svc.executeADB = func(_ context.Context, _ string, _ string, _ []orchestrator.LockKey, _ func(context.Context) error, _ string, _ map[string]any) (map[string]any, error) {
		_ = os.MkdirAll(filepath.Dir(shotPath), 0o755)
		_ = os.WriteFile(shotPath, []byte("png"), 0o600)
		return map[string]any{"status": "ACTION_REQUIRED", "screenshot": shotPath, "reason": "Виявлено капчу"}, context.Canceled
	}
	_, err = svc.Run(ctx, Options{Account: accID})
	if err == nil {
		t.Fatal("expected ACTION_REQUIRED error")
	}
	dev, _ = svc.Store.GetDevice(ctx, devID)
	acc, _ := svc.Store.PublisherAccount(ctx, accID)
	if dev.Status != "ACTION_REQUIRED" || acc.Session != "ACTION_REQUIRED" || !strings.Contains(bot.messages[len(bot.messages)-1], shotPath) {
		t.Fatalf("breaker state invalid: dev=%+v acc=%+v msgs=%+v", dev, acc, bot.messages)
	}
}

func TestADBUnsentSlotNeverAsksTheOperator(t *testing.T) {
	ctx := context.Background()
	svc, accID, pubID, devID := androidFixture(t, "tiktok")
	svc.executeADB = func(context.Context, string, string, []orchestrator.LockKey, func(context.Context) error, string, map[string]any) (map[string]any, error) {
		return map[string]any{"status": "OFFLINE", "reason": "adb завершився з кодом 1"}, context.DeadlineExceeded
	}
	if _, err := svc.Run(ctx, Options{Account: accID}); err == nil {
		t.Fatal("expected a reported problem")
	}
	pubs, _ := svc.Store.ListAndroidPublications(ctx, "SCHEDULED")
	dev, _ := svc.Store.GetDevice(ctx, devID)
	acc, _ := svc.Store.PublisherAccount(ctx, accID)
	if len(pubs) != 1 || pubs[0].ID != pubID || pubs[0].NextRetryAt == nil || dev.Status != "OFFLINE" || acc.Session != "ACTIVE" {
		t.Fatalf("slot must wait for the phone: %+v dev=%s session=%s", pubs, dev.Status, acc.Session)
	}

	// The same report after the commit point is a different story: the post may be online.
	if _, err := svc.Store.Writer().Exec("UPDATE publications SET status='PUBLISHING',commit_point_reached=1 WHERE id=?", pubID); err != nil {
		t.Fatal(err)
	}
	if ok, err := svc.Store.DeferAndroid(ctx, pubID, "offline", svc.now(), svc.now()); err != nil || ok {
		t.Fatal("a committed upload was rescheduled", ok, err)
	}
}
