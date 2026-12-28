package publisher

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/meta"
	"farms/migrations"
)

func setupWarmupStore(t *testing.T, now time.Time) (string, *db.Store, db.Brand) {
	t.Helper()
	ctx := context.Background()
	root := t.TempDir()
	store, err := db.Open(filepath.Join(root, "data", "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := store.MigrateFS(ctx, migrations.FS); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "temp"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "temp", "video.mp4"), []byte("video"), 0o600); err != nil {
		t.Fatal(err)
	}
	b, err := store.CreateBrand(ctx, db.Brand{
		Slug: "b1", Name: "Brand One", Niche: "tech", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC",
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	return root, store, b
}

func seedReadyPub(t *testing.T, store *db.Store, brandID, accID, platform string, idx int, at time.Time) db.Publication {
	t.Helper()
	ctx := context.Background()
	src, _, err := store.AddOrGetSource(ctx, fmt.Sprintf("https://youtu.be/src%08d", idx), at)
	if err != nil {
		t.Fatal(err)
	}
	clip, _, err := store.CreateOrGetClip(ctx, db.SourceClip{
		SourceID: src.ID, StartMs: 0, EndMs: 10000, RecipeID: "r",
	}, at)
	if err != nil {
		t.Fatal(err)
	}
	v, _, err := store.CreateOrGetVariant(ctx, db.Variant{
		ClipID: clip.ID, BrandID: brandID, RecipeID: "r", Language: "en-US",
	}, at)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Writer().Exec(`UPDATE variants SET status='READY', video_path='temp/video.mp4' WHERE id=?`, v.ID); err != nil {
		t.Fatal(err)
	}
	pub, _, err := store.CreateOrGetPublication(ctx, db.Publication{
		VariantID: v.ID, AccountID: accID, Platform: platform, ScheduledAt: db.FormatTime(at),
	}, at)
	if err != nil {
		t.Fatal(err)
	}
	return pub
}

func newCamoufoxAccount(t *testing.T, store *db.Store, id, brandID, platform, handle, status string, started *string, warmupDays, maxPerDay int, at time.Time) db.PlatformAccount {
	t.Helper()
	ctx := context.Background()
	acc, err := store.CreateAccount(ctx, db.PlatformAccount{
		ID: id, BrandID: brandID, Platform: platform, Handle: handle, AccountStatus: status,
		WarmupStartedAt: started, WarmupDays: warmupDays, MaxPostsPerDay: maxPerDay,
		PostingWindowStart: "00:00", PostingWindowEnd: "23:59",
	}, at)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.ConfigurePublisher(ctx, acc.ID, db.PublisherSettings{Mode: "camoufox"}); err != nil {
		t.Fatal(err)
	}
	if err := store.SetSession(ctx, acc.ID, "ACTIVE", ""); err != nil {
		t.Fatal(err)
	}
	return acc
}

func TestWarmupRampUpStagesAndGraduation(t *testing.T) {
	ctx := context.Background()
	day0 := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	root, store, brand := setupWarmupStore(t, day0)
	started := db.FormatTime(day0)
	acc := newCamoufoxAccount(t, store, "", brand.ID, "youtube", "@warm_yt", "WARMING_UP", &started, 4, 2, day0)

	for i := 1; i <= 5; i++ {
		seedReadyPub(t, store, brand.ID, acc.ID, "youtube", i, day0.Add(-time.Minute))
	}

	curNow := day0
	svc := Service{
		Root:     root,
		LockPath: filepath.Join(root, "data", "factory.lock"),
		Store:    store,
		Config:   config.Config{DiskMinFreeGB: 1},
		now:      func() time.Time { return curNow },
		execute: func(ctx context.Context, _ string, q request) (outcome, error) {
			return outcome{state: "PUBLISHED", link: "https://www.youtube.com/shorts/dQw4w9WgXcQ"}, q.commit(ctx)
		},
	}

	// Day 0 (first half): 1 post published, remaining 4 blocked by 2-day gap / daily cap.
	if rep, err := svc.Run(ctx, Options{}); err != nil || rep.Published != 1 || rep.Blocked != 4 {
		t.Fatalf("day 0: rep=%+v err=%v", rep, err)
	}
	// Day 1 (first half): still inside 2-day gap -> 0 published.
	curNow = day0.Add(24 * time.Hour)
	if rep, err := svc.Run(ctx, Options{}); err != nil || rep.Published != 0 || rep.Blocked != 4 {
		t.Fatalf("day 1: rep=%+v err=%v", rep, err)
	}
	// Day 2 (second half): 1 post/day allowed -> 1 published, 3 blocked.
	curNow = day0.Add(48 * time.Hour)
	if rep, err := svc.Run(ctx, Options{}); err != nil || rep.Published != 1 || rep.Blocked != 3 {
		t.Fatalf("day 2: rep=%+v err=%v", rep, err)
	}
	// Day 3 (second half): 1 post/day allowed -> 1 published, 2 blocked.
	curNow = day0.Add(72 * time.Hour)
	if rep, err := svc.Run(ctx, Options{}); err != nil || rep.Published != 1 || rep.Blocked != 2 {
		t.Fatalf("day 3: rep=%+v err=%v", rep, err)
	}
	// Day 4 (warmup complete): graduates to ACTIVE and publishes up to MaxPostsPerDay=2.
	curNow = day0.Add(96 * time.Hour)
	if rep, err := svc.Run(ctx, Options{}); err != nil || rep.Published != 2 || rep.Blocked != 0 {
		t.Fatalf("day 4: rep=%+v err=%v", rep, err)
	}
	got, err := store.PublisherAccount(ctx, acc.ID)
	if err != nil || got.AccountStatus != "ACTIVE" {
		t.Fatalf("expected graduation to ACTIVE, got %+v err=%v", got, err)
	}
}

func TestSameBrandPlatformMultiChannelIsolation(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	root, store, brand := setupWarmupStore(t, now)
	started := db.FormatTime(now)
	ch1 := newCamoufoxAccount(t, store, "acc_yt_ch1", brand.ID, "youtube", "@chan_one", "ACTIVE", nil, 0, 1, now)
	ch2 := newCamoufoxAccount(t, store, "acc_yt_ch2", brand.ID, "youtube", "@chan_two", "WARMING_UP", &started, 4, 2, now)
	p1 := seedReadyPub(t, store, brand.ID, ch1.ID, "youtube", 10, now.Add(-2*time.Minute))
	p2 := seedReadyPub(t, store, brand.ID, ch2.ID, "youtube", 11, now.Add(-time.Minute))

	seen := map[string]string{}
	svc := Service{
		Root:     root,
		LockPath: filepath.Join(root, "data", "factory.lock"),
		Store:    store,
		Config:   config.Config{DiskMinFreeGB: 1},
		now:      func() time.Time { return now },
		execute: func(ctx context.Context, _ string, q request) (outcome, error) {
			seen[filepath.Base(q.profile)] = q.handle + ":" + q.id
			return outcome{state: "PUBLISHED", link: "https://www.youtube.com/shorts/dQw4w9WgXcQ"}, q.commit(ctx)
		},
	}

	rep, err := svc.Run(ctx, Options{})
	if err != nil || rep.Published != 2 || rep.Blocked != 0 {
		t.Fatalf("expected both channels on same brand+platform to publish: rep=%+v err=%v", rep, err)
	}
	if seen[ch1.ID] != "@chan_one:"+p1.ID || seen[ch2.ID] != "@chan_two:"+p2.ID {
		t.Fatalf("unexpected channel execution map: %+v", seen)
	}
}

func TestMetaMultiTickNonBlockingAndErrorAlert(t *testing.T) {
	ctx := context.Background()
	if _, err := meta.New(config.Config{}, "instagram"); !errors.Is(err, meta.ErrDisabled) {
		t.Fatalf("expected ErrDisabled for unconfigured instagram, got %v", err)
	}
	if _, err := meta.New(config.Config{}, "threads"); !errors.Is(err, meta.ErrDisabled) {
		t.Fatalf("expected ErrDisabled for unconfigured threads, got %v", err)
	}

	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	root, store, brand := setupWarmupStore(t, now)
	igAcc, err := store.CreateAccount(ctx, db.PlatformAccount{
		BrandID: brand.ID, Platform: "instagram", Handle: "@ig_official", ExecutionMode: "official_api",
		AccountStatus: "ACTIVE", MaxPostsPerDay: 1, PostingWindowStart: "00:00", PostingWindowEnd: "23:59",
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.ConfigurePublisher(ctx, igAcc.ID, db.PublisherSettings{Mode: "official_api", Visibility: "public"}); err != nil {
		t.Fatal(err)
	}
	ytAcc := newCamoufoxAccount(t, store, "acc_yt_side", brand.ID, "youtube", "@yt_side", "ACTIVE", nil, 0, 1, now)

	pIG1 := seedReadyPub(t, store, brand.ID, igAcc.ID, "instagram", 20, now.Add(-3*time.Minute))
	pIG2 := seedReadyPub(t, store, brand.ID, igAcc.ID, "instagram", 21, now.Add(-2*time.Minute))
	_ = seedReadyPub(t, store, brand.ID, ytAcc.ID, "youtube", 22, now.Add(-time.Minute))

	fm := &fakeMetaClient{statuses: []string{"IN_PROGRESS", "FINISHED"}, name: "ig_official"}
	bot := &spy{}
	curNow := now
	svc := Service{
		Root: root, LockPath: filepath.Join(root, "data", "factory.lock"), Store: store, Bot: bot,
		Config:      config.Config{DiskMinFreeGB: 1, Extras: map[string]string{"META_MEDIA_BASE_URL": "https://media.example.com"}},
		metaFactory: func(string) (metaClient, error) { return fm, nil },
		now:         func() time.Time { return curNow },
		execute: func(ctx context.Context, _ string, q request) (outcome, error) {
			return outcome{state: "PUBLISHED", link: "https://www.youtube.com/shorts/dQw4w9WgXcQ"}, q.commit(ctx)
		},
	}

	// Tick 1: pIG1 -> IN_PROGRESS (blocks pIG2 same day, does NOT block ytAcc!).
	rep1, err := svc.Run(ctx, Options{})
	if err != nil || rep1.Published != 1 || rep1.Blocked != 1 || fm.created != 1 {
		t.Fatalf("tick 1: rep=%+v fm=%+v err=%v", rep1, fm, err)
	}
	mc, ok, err := store.GetMetaContainer(ctx, pIG1.ID)
	if err != nil || !ok || mc.Status != "IN_PROGRESS" {
		t.Fatalf("expected IN_PROGRESS container, got ok=%t mc=%+v err=%v", ok, mc, err)
	}

	if report, err := store.RecoverStartup(ctx, "restart", now.Add(time.Minute)); err != nil || report.Check != 0 || report.Jobs != 0 {
		t.Fatalf("legitimate Meta poll treated as crash: %+v %v", report, err)
	}
	// Tick 2: pIG1 -> FINISHED -> Publish -> PUBLISHED; pIG2 blocked by daily limit.
	curNow = now.Add(3 * time.Minute)
	rep2, err := svc.Run(ctx, Options{})
	if err != nil || rep2.Published != 1 || rep2.Blocked != 1 || fm.published != 1 {
		t.Fatalf("tick 2: rep=%+v fm=%+v err=%v", rep2, fm, err)
	}

	// Next day: pIG2 hits Meta ERROR -> ACTION_REQUIRED + Telegram alert.
	curNow = now.Add(25 * time.Hour)
	fm.statuses = []string{"ERROR"}
	bot.messages = nil
	rep3, err := svc.Run(ctx, Options{Publication: pIG2.ID})
	if err == nil || rep3.Blocked != 1 {
		t.Fatalf("tick 3 expected error and blocked=1: rep=%+v err=%v", rep3, err)
	}
	var pubStatus string
	if qErr := store.Reader().QueryRow(`SELECT status FROM publications WHERE id=?`, pIG2.ID).Scan(&pubStatus); qErr != nil || pubStatus != "ACTION_REQUIRED" {
		t.Fatalf("expected ACTION_REQUIRED, got %q err=%v", pubStatus, qErr)
	}
	if len(bot.messages) == 0 || !strings.Contains(bot.messages[0], "ACTION_REQUIRED") || !strings.Contains(bot.messages[0], igAcc.ID) {
		t.Fatalf("expected Telegram ACTION_REQUIRED alert, got %+v", bot.messages)
	}
}
