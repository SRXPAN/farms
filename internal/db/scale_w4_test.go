package db_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"farms/internal/db"
	"farms/migrations"
)

func TestW4StageLeasesMultiAccountAndDeferredTopicQuota(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	store, err := db.Open(filepath.Join(root, "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.MigrateFS(ctx, migrations.FS); err != nil {
		t.Fatal(err)
	}
	lockPath := filepath.Join(root, "data", "factory.lock")

	// 1. Independent stage leases (collect, produce, publish) can run concurrently; duplicate same stage fails.
	lCollect, err := store.AcquireStageLease(ctx, lockPath, db.StageCollect, 200*time.Millisecond)
	if err != nil {
		t.Fatalf("acquire collect: %v", err)
	}
	lProduce, err := store.AcquireStageLease(ctx, lockPath, db.StageProduce, 200*time.Millisecond)
	if err != nil {
		t.Fatalf("acquire produce alongside collect: %v", err)
	}
	lPublish, err := store.AcquireStageLease(ctx, lockPath, db.StagePublish, 200*time.Millisecond)
	if err != nil {
		t.Fatalf("acquire publish alongside collect+produce: %v", err)
	}
	if _, err := store.AcquireStageLease(ctx, lockPath, db.StageCollect, 200*time.Millisecond); !errors.Is(err, db.ErrDaemonAlreadyRunning) {
		t.Fatalf("expected ErrDaemonAlreadyRunning on duplicate stage, got %v", err)
	}
	time.Sleep(110 * time.Millisecond) // allow at least one heartbeat refresh
	if err := lCollect.Release(); err != nil {
		t.Fatalf("release collect: %v", err)
	}
	_ = lProduce.Release()
	_ = lPublish.Release()
	if lAgain, err := store.AcquireStageLease(ctx, lockPath, db.StageCollect, time.Minute); err != nil {
		t.Fatalf("re-acquire collect after release: %v", err)
	} else {
		_ = lAgain.Release()
	}

	// 2. Runtime state persistence across restarts.
	now := time.Now().UTC()
	if err := store.SetRuntimeState(ctx, "autopilot_enabled", "true", now); err != nil {
		t.Fatal(err)
	}
	if val, ok, err := store.GetRuntimeState(ctx, "autopilot_enabled"); err != nil || !ok || val != "true" {
		t.Fatalf("runtime state mismatch: val=%q ok=%v err=%v", val, ok, err)
	}

	// 3. CanRunTopic does NOT burn last_run_at before MarkTopicRan is called.
	b, err := store.CreateBrand(ctx, db.Brand{Name: "B", Slug: "b", Niche: "tech", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC"}, now)
	if err != nil {
		t.Fatal(err)
	}
	top, err := store.CreateTopic(ctx, b.ID, "ai news", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetAutoTopic(ctx, top.ID, true, 1, 5); err != nil {
		t.Fatal(err)
	}
	at := db.AutoTopic{ID: top.ID, Zone: "UTC", Posts: 1, Min: 5}
	ok1, err := store.CanRunTopic(ctx, at, now)
	ok2, err2 := store.CanRunTopic(ctx, at, now)
	if err != nil || err2 != nil || !ok1 || !ok2 {
		t.Fatalf("CanRunTopic must not consume quota prematurely: ok1=%v ok2=%v err=%v/%v", ok1, ok2, err, err2)
	}
	if err := store.MarkTopicRan(ctx, top.ID, now); err != nil {
		t.Fatal(err)
	}
	if ok3, err := store.CanRunTopic(ctx, at, now.Add(time.Minute)); err != nil || ok3 {
		t.Fatalf("expected MarkTopicRan to gate immediate rerun: ok=%v err=%v", ok3, err)
	}

	// 4. ListDueAutoPublications single JOIN filters out historical PUBLISHED rows.
	acc, err := store.CreateAccount(ctx, db.PlatformAccount{ID: "acc_multi_1", BrandID: b.ID, Platform: "youtube", Handle: "@multi1", ExecutionMode: "manual_outbox"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateAccount(ctx, db.PlatformAccount{ID: "acc_multi_2", BrandID: b.ID, Platform: "youtube", Handle: "@multi2", ExecutionMode: "manual_outbox"}, now); err != nil {
		t.Fatalf("expected second account on same brand+platform: %v", err)
	}
	if err := store.ConfigurePublisher(ctx, acc.ID, db.PublisherSettings{Mode: "camoufox", Visibility: "private"}); err != nil {
		t.Fatal(err)
	}
	src, _, _ := store.AddOrGetSource(ctx, "https://youtu.be/w4due123456", now)
	clip, _, _ := store.CreateOrGetClip(ctx, db.SourceClip{SourceID: src.ID, StartMs: 0, EndMs: 5000, RecipeID: "r"}, now)
	v1, _, _ := store.CreateOrGetVariant(ctx, db.Variant{ClipID: clip.ID, BrandID: b.ID, RecipeID: "r", Language: "en-US"}, now)
	pDue, _, err := store.CreateOrGetPublication(ctx, db.Publication{VariantID: v1.ID, AccountID: acc.ID, Platform: "youtube", ScheduledAt: db.FormatTime(now)}, now)
	if err != nil {
		t.Fatal(err)
	}
	due, err := store.ListDueAutoPublications(ctx, "", "")
	if err != nil || len(due) != 1 || due[0].Detail.ID != pDue.ID || due[0].Account.Handle != "@multi1" {
		t.Fatalf("unexpected ListDueAutoPublications: %+v err=%v", due, err)
	}
}
