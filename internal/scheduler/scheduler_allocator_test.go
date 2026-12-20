package scheduler

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/pipeline"
)

func TestCycleAllocationOnceAndFailureIsolation(t *testing.T) {
	ctx := context.Background()
	root, store := openTestStore(t, false)
	now := time.Now().UTC()
	b, err := store.CreateBrand(ctx, db.Brand{
		Slug: "alloc", Name: "Alloc", Niche: "tech", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC",
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	a, err := store.CreateAccount(ctx, db.PlatformAccount{BrandID: b.ID, Platform: "youtube", Handle: "@alloc"}, now)
	if err != nil {
		t.Fatal(err)
	}
	var warnings []string
	loop := New(pipeline.PassOptions{
		Store: store, Root: root, LockPath: filepath.Join(root, "data", "factory.lock"),
		Config: config.Config{AllocatorMode: "manual"}, DryRun: true,
	}, config.Growth{}, func(msg string) { warnings = append(warnings, msg) })
	if err := loop.runAllocator(ctx); err != nil {
		t.Fatal(err)
	}
	if history, err := store.AllocatorHistory(ctx, 10); err != nil || len(history) != 0 {
		t.Fatal(history, err)
	}
	loop.Options.DryRun = false
	// Force independent failures in allocation and the subsequent channels stage.
	loop.Options.Config.AllocatorMode = "invalid"
	if _, err := store.Writer().Exec("ALTER TABLE source_channels RENAME TO unavailable_channels"); err != nil {
		t.Fatal(err)
	}
	loop.cycle(ctx)
	got := strings.Join(warnings, " ")
	if !strings.Contains(got, "Autopilot · allocator") || !strings.Contains(got, "Autopilot · channels") {
		t.Fatalf("later stages must run after allocation failed: %v", warnings)
	}
	if _, err := store.Writer().Exec("ALTER TABLE unavailable_channels RENAME TO source_channels"); err != nil {
		t.Fatal(err)
	}
	loop.Options.Config.AllocatorMode = "manual"
	warnings = nil
	loop.cycle(ctx)
	loop.cycle(ctx)
	history, err := store.AllocatorHistory(ctx, 10)
	if err != nil || len(history) != 1 || history[0].AccountID != a.ID || !history[0].OverriddenByManual {
		t.Fatalf("daily retry, manual fallback or deduplication failed: %+v %v %v", history, err, warnings)
	}
}
