package devices_test

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/devices"
	"farms/internal/orchestrator"
	"farms/migrations"
)

type spyBot struct {
	mu   sync.Mutex
	msgs []string
}

func (b *spyBot) Notify(_ context.Context, _, text, _ string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.msgs = append(b.msgs, text)
}

func TestDevicesServiceScanDumpPublishAndExclusivity(t *testing.T) {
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

	now := time.Date(2026, 12, 15, 11, 0, 0, 0, time.UTC)
	bot := &spyBot{}
	var activeCount atomic.Int32
	var maxConcurrent atomic.Int32

	svc := devices.Service{
		Root:   root,
		Store:  store,
		Config: config.Config{Extras: map[string]string{"ALLOW_EXPERIMENTAL_ADB": "true"}},
		Pools:  orchestrator.NewPools(1, 2, 2),
		Bot:    bot,
		Now:    func() time.Time { return now },
		Execute: func(ctx context.Context, _ string, _ string, _ []orchestrator.LockKey, beforePublish func(context.Context) error, _ string, payload map[string]any) (map[string]any, error) {
			switch payload["action"] {
			case "scan":
				return map[string]any{
					"devices": []map[string]any{
						{"serial": "SER123", "state": "device", "model": "Pixel_8", "android_version": "15", "battery_pct": 88, "temperature_c": 33.4},
					},
				}, nil
			case "dump_ui":
				return map[string]any{
					"screenshot": filepath.Join(root, "logs", "devices", "SER123.png"),
					"xml_path":   filepath.Join(root, "logs", "devices", "SER123.xml"),
				}, nil
			case "publish":
				cur := activeCount.Add(1)
				if cur > maxConcurrent.Load() {
					maxConcurrent.Store(cur)
				}
				time.Sleep(15 * time.Millisecond)
				activeCount.Add(-1)
				if payload["title"] == "trigger_hw_pause" {
					return map[string]any{"status": "HARDWARE_PAUSED", "battery_pct": 11.0, "temperature_c": 35.0, "reason": "Низький заряд 11%"}, context.DeadlineExceeded
				}
				if payload["title"] == "trigger_breaker" {
					return map[string]any{
						"status":     "ACTION_REQUIRED",
						"screenshot": filepath.Join(root, "logs", "devices", "SER123_err.png"),
						"reason":     "Виявлено капчу",
					}, context.Canceled
				}
				if beforePublish != nil {
					if err := beforePublish(ctx); err != nil {
						return nil, err
					}
				}
				return map[string]any{"status": "PUBLISHED", "published_url": "https://tiktok.com/@pixel/video/1234", "battery_pct": 86.0, "temperature_c": 34.0}, nil
			}
			return nil, nil
		},
	}

	scanned, err := svc.Scan(ctx)
	if err != nil || len(scanned) != 1 || scanned[0].Serial != "SER123" || scanned[0].Status != "ONLINE" {
		t.Fatalf("Scan: %+v, err=%v", scanned, err)
	}
	devID := scanned[0].ID

	dump, err := svc.DumpUI(ctx, "SER123")
	if err != nil || !strings.HasSuffix(dump.Screenshot, "SER123.png") {
		t.Fatalf("DumpUI: %+v, err=%v", dump, err)
	}

	// Verify per-serial exclusivity via ClaimDeviceBusy + Pools lock when running 2 Publish calls concurrently.
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, pErr := svc.Publish(ctx, devices.PublishRequest{
				PublicationID: "pub_1",
				AccountID:     "acc_1",
				AccountHandle: "@pixel",
				DeviceID:      devID,
				Platform:      "tiktok",
				AppPackage:    "com.zhiliaoapp.musically",
				Visibility:    "public",
				VideoPath:     "video.mp4",
				Title:         "ok",
			})
			errs <- pErr
		}()
	}
	wg.Wait()
	close(errs)
	if maxConcurrent.Load() > 1 {
		t.Fatalf("expected exclusive execution per serial, maxConcurrent=%d", maxConcurrent.Load())
	}

	// Hardware pause alert
	hwOut, err := svc.Publish(ctx, devices.PublishRequest{
		PublicationID: "pub_hw",
		AccountID:     "acc_1",
		AccountHandle: "@pixel",
		DeviceID:      devID,
		Platform:      "tiktok",
		AppPackage:    "com.zhiliaoapp.musically",
		Visibility:    "public",
		VideoPath:     "video.mp4",
		Title:         "trigger_hw_pause",
	})
	if err == nil || hwOut.RetryAfter <= 0 {
		t.Fatalf("expected hardware pause, got %+v err=%v", hwOut, err)
	}

	// Action required alert
	brkOut, err := svc.Publish(ctx, devices.PublishRequest{
		PublicationID: "pub_brk",
		AccountID:     "acc_1",
		AccountHandle: "@pixel",
		DeviceID:      devID,
		Platform:      "tiktok",
		AppPackage:    "com.zhiliaoapp.musically",
		Visibility:    "public",
		VideoPath:     "video.mp4",
		Title:         "trigger_breaker",
	})
	if err == nil || brkOut.State != "ACTION_REQUIRED" {
		t.Fatalf("expected breaker, got %+v err=%v", brkOut, err)
	}
	if len(bot.msgs) < 2 || !strings.Contains(bot.msgs[len(bot.msgs)-1], "SER123_err.png") {
		t.Fatalf("expected telegram screenshot alert, got %+v", bot.msgs)
	}
}
