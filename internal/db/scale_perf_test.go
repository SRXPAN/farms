package db_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"farms/internal/db"
	"farms/migrations"
)

func openScalePerfStore(t *testing.T) (*db.Store, string) {
	t.Helper()
	root := t.TempDir()
	store, err := db.Open(filepath.Join(root, "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := store.MigrateFS(context.Background(), migrations.FS); err != nil {
		t.Fatal(err)
	}
	return store, filepath.Join(root, "data", "factory.lock")
}

func TestScale30AccountsDueAndPublishedCutoffs(t *testing.T) {
	ctx := context.Background()
	store, _ := openScalePerfStore(t)
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)

	src, _, err := store.AddOrGetSource(ctx, "https://youtu.be/scale30src1", now)
	if err != nil {
		t.Fatal(err)
	}
	clip, _, err := store.CreateOrGetClip(ctx, db.SourceClip{SourceID: src.ID, StartMs: 0, EndMs: 12000, RecipeID: "r1"}, now)
	if err != nil {
		t.Fatal(err)
	}

	platforms := []string{"youtube", "youtube", "tiktok", "tiktok", "instagram", "instagram"}
	zones := []string{"UTC", "America/New_York", "Europe/Kyiv", "Europe/London", "Asia/Tokyo"}
	accountIDs := make([]string, 0, 30)
	brandByAccount := make(map[string]string, 30)
	varByBrand := make(map[string]string, 5)

	for bIdx := 0; bIdx < 5; bIdx++ {
		b, err := store.CreateBrand(ctx, db.Brand{
			Slug: fmt.Sprintf("brand_%d", bIdx), Name: fmt.Sprintf("Brand %d", bIdx),
			Niche: "tech", Language: "en-US", MarketCountry: "US", TargetTimezone: zones[bIdx],
		}, now)
		if err != nil {
			t.Fatal(err)
		}
		v, _, err := store.CreateOrGetVariant(ctx, db.Variant{ClipID: clip.ID, BrandID: b.ID, RecipeID: "r1", Language: "en-US"}, now)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := store.Writer().ExecContext(ctx, `UPDATE variants SET status='READY', video_path='/tmp/v.mp4' WHERE id=?`, v.ID); err != nil {
			t.Fatal(err)
		}
		varByBrand[b.ID] = v.ID

		for aIdx, plat := range platforms {
			execMode := "manual_outbox"
			if plat == "instagram" {
				execMode = "official_api"
			}
			accID := fmt.Sprintf("acc_b%d_%s_%d", bIdx, plat, aIdx)
			acc, err := store.CreateAccount(ctx, db.PlatformAccount{
				ID: accID, BrandID: b.ID, Platform: plat,
				Handle: fmt.Sprintf("@b%d_%s_%d", bIdx, plat, aIdx), ExecutionMode: execMode,
			}, now)
			if err != nil {
				t.Fatalf("create %s: %v", accID, err)
			}
			if plat != "instagram" {
				if err := store.ConfigurePublisher(ctx, acc.ID, db.PublisherSettings{Mode: "camoufox", Visibility: "private"}); err != nil {
					t.Fatal(err)
				}
			}
			if _, _, err := store.CreateOrGetPublication(ctx, db.Publication{
				VariantID: v.ID, AccountID: acc.ID, Platform: plat, ScheduledAt: db.FormatTime(now.Add(-time.Minute)),
			}, now); err != nil {
				t.Fatal(err)
			}
			accountIDs = append(accountIDs, acc.ID)
			brandByAccount[acc.ID] = b.ID
		}
	}

	// Seed historical PUBLISHED & DRAFT_UPLOADED rows before and after cutoff.
	cutoff := now.Add(-48 * time.Hour)
	histSpecs := []struct {
		accIdx int
		status string
		at     time.Time
	}{
		{0, "PUBLISHED", cutoff.Add(-12 * time.Hour)},
		{0, "DRAFT_UPLOADED", cutoff.Add(6 * time.Hour)},
		{0, "PUBLISHED", cutoff.Add(24 * time.Hour)},
		{1, "PUBLISHED", cutoff.Add(-2 * time.Hour)},
		{2, "DRAFT_UPLOADED", cutoff},
	}
	for i, hs := range histSpecs {
		accID := accountIDs[hs.accIdx]
		plat := platforms[hs.accIdx%len(platforms)]
		hClip, _, err := store.CreateOrGetClip(ctx, db.SourceClip{
			SourceID: src.ID, StartMs: int64((i + 1) * 15000), EndMs: int64((i+1)*15000 + 5000), RecipeID: "r1",
		}, hs.at)
		if err != nil {
			t.Fatal(err)
		}
		hv, _, err := store.CreateOrGetVariant(ctx, db.Variant{
			ID: fmt.Sprintf("var_hist_%d", i), ClipID: hClip.ID, BrandID: brandByAccount[accID], RecipeID: "r1", Language: "en-US",
		}, hs.at)
		if err != nil {
			t.Fatal(err)
		}
		hp, _, err := store.CreateOrGetPublication(ctx, db.Publication{
			ID: fmt.Sprintf("pub_hist_%d", i), VariantID: hv.ID, AccountID: accID, Platform: plat, ScheduledAt: db.FormatTime(hs.at),
		}, hs.at)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := store.Writer().ExecContext(ctx,
			`UPDATE publications SET status=?, published_at=?, updated_at=? WHERE id=?`,
			hs.status, db.FormatTime(hs.at), db.FormatTime(hs.at), hp.ID); err != nil {
			t.Fatal(err)
		}
	}

	due, err := store.ListDueAutoPublications(ctx, "", "")
	if err != nil || len(due) != 30 {
		t.Fatalf("expected 30 due auto publications in 1 joined query, got %d err=%v", len(due), err)
	}
	seenAcc := make(map[string]bool, 30)
	for _, item := range due {
		seenAcc[item.Account.ID] = true
		if item.Detail.BrandID != item.Account.BrandID || item.Detail.VariantID != varByBrand[item.Account.BrandID] {
			t.Fatalf("joined mismatch for %s", item.Account.ID)
		}
		if item.Account.Platform == "instagram" && item.Account.Mode != "meta_api" {
			t.Fatalf("expected instagram official_api mode=meta_api, got %s", item.Account.Mode)
		}
	}
	if len(seenAcc) != 30 {
		t.Fatalf("expected 30 distinct accounts, got %d", len(seenAcc))
	}

	lastMap, err := store.LastPublishedByAccount(ctx)
	if err != nil || len(lastMap) != 3 ||
		!lastMap[accountIDs[0]].Equal(cutoff.Add(24*time.Hour)) ||
		!lastMap[accountIDs[1]].Equal(cutoff.Add(-2*time.Hour)) ||
		!lastMap[accountIDs[2]].Equal(cutoff) {
		t.Fatalf("unexpected LastPublishedByAccount: %+v err=%v", lastMap, err)
	}
	recentMap, err := store.RecentPublishedTimestamps(ctx, cutoff)
	if err != nil || len(recentMap[accountIDs[0]]) != 2 || len(recentMap[accountIDs[1]]) != 0 || len(recentMap[accountIDs[2]]) != 1 {
		t.Fatalf("cutoff isolation failed in RecentPublishedTimestamps: %+v err=%v", recentMap, err)
	}
}

func TestScaleCanRunTopicDeferredQuota(t *testing.T) {
	ctx := context.Background()
	store, _ := openScalePerfStore(t)
	now := time.Date(2026, 12, 17, 1, 0, 0, 0, time.UTC)

	b, err := store.CreateBrand(ctx, db.Brand{
		Slug: "topb", Name: "Topic Brand", Niche: "news", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC",
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	top, err := store.CreateTopic(ctx, b.ID, "scale topic", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetAutoTopic(ctx, top.ID, true, 2, 5); err != nil {
		t.Fatal(err)
	}
	at := db.AutoTopic{ID: top.ID, Zone: "UTC", Posts: 2, Min: 5}

	// Failed storyboard attempts never call MarkTopicRan -> CanRunTopic must remain true.
	for i := 0; i < 3; i++ {
		if ok, err := store.CanRunTopic(ctx, at, now.Add(time.Duration(i)*5*time.Minute)); err != nil || !ok {
			t.Fatalf("attempt %d: expected CanRunTopic=true, got ok=%v err=%v", i, ok, err)
		}
	}
	if _, err := store.CreateTopicVideo(ctx, top, "v1", `{"scenes":["a"]}`, now); err != nil {
		t.Fatal(err)
	}
	if err := store.MarkTopicRan(ctx, top.ID, now); err != nil {
		t.Fatal(err)
	}
	if ok, err := store.CanRunTopic(ctx, at, now.Add(10*time.Minute)); err != nil || ok {
		t.Fatalf("expected same slot gated after MarkTopicRan, got ok=%v err=%v", ok, err)
	}

	slot2 := now.Add(12 * time.Hour)
	if ok, err := store.CanRunTopic(ctx, at, slot2); err != nil || !ok {
		t.Fatalf("expected slot 2 eligible, got ok=%v err=%v", ok, err)
	}
	if _, err := store.CreateTopicVideo(ctx, top, "v1", `{"scenes":["b"]}`, slot2); err != nil {
		t.Fatal(err)
	}
	if err := store.MarkTopicRan(ctx, top.ID, slot2); err != nil {
		t.Fatal(err)
	}
	if ok, err := store.CanRunTopic(ctx, at, slot2.Add(4*time.Hour)); err != nil || ok {
		t.Fatalf("expected daily quota exhausted, got ok=%v err=%v", ok, err)
	}
	if ok, err := store.CanRunTopic(ctx, at, now.Add(24*time.Hour)); err != nil || !ok {
		t.Fatalf("expected next day eligible, got ok=%v err=%v", ok, err)
	}
}

func TestScaleConcurrentStageLeases(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	store, lockPath := openScalePerfStore(t)

	stages := []string{db.StageCollect, db.StageProduce, db.StagePublish}
	leases := make([]*db.StageLease, len(stages))
	errs := make([]error, len(stages))
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i, st := range stages {
		wg.Add(1)
		go func(idx int, stage string) {
			defer wg.Done()
			<-start
			leases[idx], errs[idx] = store.AcquireStageLease(ctx, lockPath, stage, 30*time.Second)
		}(i, st)
	}
	close(start)
	wg.Wait()

	for i, st := range stages {
		if errs[i] != nil {
			t.Fatalf("concurrent AcquireStageLease(%s) failed: %v", st, errs[i])
		}
		defer func(l *db.StageLease) { _ = l.Release() }(leases[i])
	}
	for _, st := range stages {
		if _, err := store.AcquireStageLease(ctx, lockPath, st, 30*time.Second); !errors.Is(err, db.ErrDaemonAlreadyRunning) {
			t.Fatalf("expected ErrDaemonAlreadyRunning for active %s, got %v", st, err)
		}
	}
}
