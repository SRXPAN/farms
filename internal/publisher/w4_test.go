package publisher

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/migrations"
)

type fakeMetaClient struct {
	statuses  []string
	created   int
	published int
	user      string
	name      string // whose account is connected
	asked     int
	nameErr   error
	video     error
}

func (f *fakeMetaClient) Create(_ context.Context, _, _ string) (string, error) {
	f.created++
	return "9001", nil
}
func (f *fakeMetaClient) Status(_ context.Context, _ string) (string, error) {
	if len(f.statuses) == 0 {
		return "FINISHED", nil
	}
	s := f.statuses[0]
	if len(f.statuses) > 1 {
		f.statuses = f.statuses[1:]
	}
	return s, nil
}
func (f *fakeMetaClient) User() string {
	if f.user == "" {
		return "178"
	}
	return f.user
}
func (f *fakeMetaClient) Username(context.Context) (string, error) {
	f.asked++
	return strings.TrimPrefix(f.name, "@"), f.nameErr
}
func (f *fakeMetaClient) Reach(context.Context, string, int64) error { return f.video }
func (f *fakeMetaClient) Publish(_ context.Context, _ string) (string, error) {
	f.published++
	return "9002", nil
}

func TestW4MetaCycleAndWarmupRampUp(t *testing.T) {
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

	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	b, err := store.CreateBrand(ctx, db.Brand{Name: "IG", Slug: "ig", Niche: "tech", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC"}, now)
	if err != nil {
		t.Fatal(err)
	}
	started := db.FormatTime(now)
	acc, err := store.CreateAccount(ctx, db.PlatformAccount{
		BrandID: b.ID, Platform: "instagram", Handle: "@ig_meta", ExecutionMode: "official_api",
		AccountStatus: "WARMING_UP", WarmupStartedAt: &started, WarmupDays: 4, MaxPostsPerDay: 2,
		PostingWindowStart: "09:00", PostingWindowEnd: "21:00",
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.ConfigurePublisher(ctx, acc.ID, db.PublisherSettings{Mode: "official_api", Visibility: "public"}); err != nil {
		t.Fatal(err)
	}
	src, _, _ := store.AddOrGetSource(ctx, "https://youtu.be/meta1234567", now)
	clip1, _, _ := store.CreateOrGetClip(ctx, db.SourceClip{SourceID: src.ID, StartMs: 0, EndMs: 5000, RecipeID: "r"}, now)
	clip2, _, _ := store.CreateOrGetClip(ctx, db.SourceClip{SourceID: src.ID, StartMs: 6000, EndMs: 11000, RecipeID: "r"}, now)
	v1, _, _ := store.CreateOrGetVariant(ctx, db.Variant{ClipID: clip1.ID, BrandID: b.ID, RecipeID: "r", Language: "en-US"}, now)
	v2, _, _ := store.CreateOrGetVariant(ctx, db.Variant{ClipID: clip2.ID, BrandID: b.ID, RecipeID: "r", Language: "en-US"}, now)
	p1, _, _ := store.CreateOrGetPublication(ctx, db.Publication{VariantID: v1.ID, AccountID: acc.ID, Platform: "instagram", ScheduledAt: db.FormatTime(now.Add(-time.Minute))}, now)
	p2, _, _ := store.CreateOrGetPublication(ctx, db.Publication{VariantID: v2.ID, AccountID: acc.ID, Platform: "instagram", ScheduledAt: db.FormatTime(now.Add(-time.Minute))}, now)
	_, _ = store.Writer().Exec(`UPDATE variants SET status='READY' WHERE id IN (?,?)`, v1.ID, v2.ID)

	fm := &fakeMetaClient{statuses: []string{"IN_PROGRESS", "FINISHED"}, name: "IG_meta"}
	curNow := now
	svc := Service{
		Root:     root,
		LockPath: filepath.Join(root, "data", "factory.lock"),
		Store:    store,
		Config:   config.Config{DiskMinFreeGB: 1, Extras: map[string]string{"META_MEDIA_BASE_URL": "https://media.example.com"}},
		metaFactory: func(string) (metaClient, error) {
			return fm, nil
		},
		now: func() time.Time { return curNow },
	}

	// Tick 1: creates container for p1 -> IN_PROGRESS (p2 blocked? No, p1 not yet PUBLISHED; actually p2 would also try unless p1 is targeted).
	rep1, err := svc.Run(ctx, Options{Account: acc.ID, Publication: p1.ID})
	if err != nil || fm.created != 1 || fm.published != 0 || rep1.Published != 0 {
		t.Fatalf("tick 1 unexpected: rep=%+v fm=%+v err=%v", rep1, fm, err)
	}
	// Tick 2 (3 min later): polls Status -> FINISHED -> Publish -> PUBLISHED.
	curNow = now.Add(3 * time.Minute)
	rep2, err := svc.Run(ctx, Options{Account: acc.ID, Publication: p1.ID})
	if err != nil || fm.published != 1 || rep2.Published != 1 {
		t.Fatalf("tick 2 unexpected: rep=%+v fm=%+v err=%v", rep2, fm, err)
	}

	// Day 1 (+24h): still inside 2-day Ramp-Up gap -> p2 must be blocked!
	curNow = now.Add(24 * time.Hour)
	if rep3, err := svc.Run(ctx, Options{Account: acc.ID}); err != nil || rep3.Published != 0 || rep3.Blocked != 1 {
		t.Fatalf("expected 2-day warmup gap to block p2 on day 1: rep=%+v err=%v", rep3, err)
	}

	// Day 4 (+96h): warmup complete -> p2 publishes AND account graduates to ACTIVE!
	curNow = now.Add(96 * time.Hour)
	rep4, err := svc.Run(ctx, Options{Account: acc.ID})
	if err != nil || rep4.Published != 1 {
		t.Fatalf("expected p2 to publish after warmup graduation: rep=%+v err=%v", rep4, err)
	}
	gotAcc, err := store.PublisherAccount(ctx, acc.ID)
	if err != nil || gotAcc.AccountStatus != "ACTIVE" {
		t.Fatalf("expected WARMING_UP account to graduate to ACTIVE, got %q err=%v", gotAcc.AccountStatus, err)
	}
	_ = p2
}
