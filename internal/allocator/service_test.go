package allocator

import (
	"context"
	"math"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"farms/internal/db"
	"farms/migrations"
)

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func fixture(t *testing.T) (Service, db.PlatformAccount) {
	t.Helper()
	ctx := context.Background()
	store, err := db.Open(filepath.Join(t.TempDir(), "alloc.db"))
	check(t, err)
	t.Cleanup(func() { _ = store.Close() })
	check(t, store.MigrateFS(ctx, migrations.FS))
	old := epoch.Add(-30 * 24 * time.Hour)
	b, err := store.CreateBrand(ctx, db.Brand{
		Slug: "alloc", Name: "Alloc", Niche: "tech", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC",
	}, old)
	check(t, err)
	a, err := store.CreateAccount(ctx, db.PlatformAccount{
		BrandID: b.ID, Platform: "youtube", Handle: "@alloc", AccountStatus: "ACTIVE", MaxPostsPerDay: 2,
	}, old)
	check(t, err)
	return Service{Store: store, Now: func() time.Time { return epoch }}, a
}

func seedRevenue(t *testing.T, store *db.Store, a db.PlatformAccount) {
	t.Helper()
	ctx := context.Background()
	old := epoch.Add(-7 * 24 * time.Hour)
	source, _, err := store.AddOrGetSource(ctx, "https://youtu.be/geo12345678", old)
	check(t, err)
	for i := range 15 {
		clip, _, err := store.CreateOrGetClip(ctx, db.SourceClip{
			SourceID: source.ID, StartMs: int64(i * 5000), EndMs: int64((i + 1) * 5000), RecipeID: "r",
		}, old)
		check(t, err)
		v, _, err := store.CreateOrGetVariant(ctx, db.Variant{
			ClipID: clip.ID, BrandID: a.BrandID, Language: "en-US", RecipeID: "r",
		}, old)
		check(t, err)
		at := epoch.Add(-time.Duration(90+i) * time.Hour)
		p, _, err := store.CreateOrGetPublication(ctx, db.Publication{
			VariantID: v.ID, AccountID: a.ID, Platform: a.Platform, ScheduledAt: db.FormatTime(at),
		}, at)
		check(t, err)
		_, err = store.Writer().Exec("UPDATE publications SET status='PUBLISHED',studio_visibility='public',published_at=? WHERE id=?", db.FormatTime(at), p.ID)
		check(t, err)
		views := int64(1000)
		check(t, store.SaveMetric(ctx, p.ID, db.Metric{Views: &views}, nil, at.Add(72*time.Hour)))
	}
	check(t, store.SetRate(ctx, a.ID, "2026-12", 310, 0))
	check(t, store.BookRevenue(ctx, a.ID, "2026-12", "payout", 3100))
	api := int64(1_100_000)
	check(t, store.RecordUsage(ctx, db.Usage{
		At: epoch, Brands: []string{a.BrandID}, Model: "example", Micro: &api, Success: true,
	}))
}

func TestPreviewRechecksLocksAndWeeklyBoundary(t *testing.T) {
	ctx := context.Background()
	svc, a := fixture(t)
	s := svc.Store
	seedRevenue(t, s, a)
	_, err := s.EditRegion(ctx, "US", epoch, func(p *db.RegionPolicy) error {
		p.DefaultShortsFormat = 70
		return nil
	})
	check(t, err)
	preview, err := svc.Preview(ctx)
	check(t, err)
	if len(preview.Decisions) != 1 || preview.WindowDays != 14 || len(preview.Pairs) != 8 {
		t.Fatal(preview)
	}
	d := preview.Decisions[0]
	// December payout $14 less $1.40 proxy and $1.10 API for 15,000 views.
	if d.NewLimit != 3 || d.FormatSec != 70 || d.ProfitScore == nil || math.Abs(*d.ProfitScore-11.5/15*1000) > 1e-8 {
		t.Fatal(d, preview.Channels)
	}
	var limit, format, runs, marked int
	check(t, s.Reader().QueryRow(`SELECT max_posts_per_day,format_sec,(SELECT count(*) FROM allocator_runs),
 (SELECT count(*) FROM runtime_state WHERE key='allocator_last_utc_day') FROM platform_accounts WHERE id=?`, a.ID).
		Scan(&limit, &format, &runs, &marked))
	if limit != 2 || format != 40 || runs != 0 || marked != 0 {
		t.Fatal("preview mutated account or ledger", limit, format, runs, marked)
	}
	setLock := func(limit int) {
		_, err := s.EditChannelAllocation(ctx, a.ID, epoch, func(c *db.ChannelAllocation) error {
			c.LockDailyLimit = limit
			return nil
		})
		check(t, err)
	}
	setLock(4)
	applied, err := svc.Apply(ctx)
	check(t, err)
	d = applied.Decisions[0]
	if !d.OverriddenByManual || d.NewLimit != 4 || d.FormatSec != 70 || d.ReplicationSlots != 0 {
		t.Fatal(d)
	}
	setLock(0)
	for _, step := range []struct {
		delta time.Duration
		want  int
	}{
		{0, 4}, {7*24*time.Hour - time.Millisecond, 4}, {7 * 24 * time.Hour, 5}, {7 * 24 * time.Hour, 5},
	} {
		now := epoch.Add(step.delta)
		svc.Now = func() time.Time { return now }
		got, err := svc.Apply(ctx)
		check(t, err)
		if got.Decisions[0].NewLimit != step.want {
			t.Fatal(step, got.Decisions[0])
		}
		lanes, err := s.CloneLanes(ctx, now)
		check(t, err)
		if len(lanes) != 1 || lanes[0].Remaining != got.ShareReport.Correction.Slots || lanes[0].Remaining < 1 || lanes[0].Remaining > 2 || lanes[0].AccountID != a.ID || lanes[0].FormatSec != 70 {
			t.Fatal(lanes, got.Decisions[0])
		}
	}
	history, err := s.AllocatorHistory(ctx, 10)
	check(t, err)
	if len(history) != 5 || history[0].OldLimit != 5 || history[0].NewLimit != 5 || !history[4].OverriddenByManual {
		t.Fatal(history)
	}
}

func TestDailyOnceAcrossConcurrentWorkersAndUTC(t *testing.T) {
	ctx := context.Background()
	svc, account := fixture(t)
	svc.DefaultMode = "manual"
	first := time.Date(2026, 12, 19, 0, 30, 0, 0, time.FixedZone("local", 3600))
	svc.Now = func() time.Time { return first }
	var wg sync.WaitGroup
	var written atomic.Int32
	for range 6 {
		wg.Go(func() {
			p, err := svc.RunDaily(ctx)
			if err != nil {
				t.Error(err)
			} else if !p.Skipped {
				written.Add(1)
				if len(p.Decisions) != 1 || !p.Decisions[0].OverriddenByManual || p.Decisions[0].AccountID != account.ID {
					t.Error(p)
				}
			}
		})
	}
	wg.Wait()
	if written.Load() != 1 {
		t.Fatal(written.Load())
	}
	svc.Now = func() time.Time { return first.Add(30 * time.Minute) }
	check(t, svc.Store.SetAllocatorMode(ctx, "auto", first))
	p, err := svc.RunDaily(ctx)
	check(t, err)
	if p.Skipped || p.Mode != "auto" || p.Decisions[0].OverriddenByManual {
		t.Fatal(p)
	}
	history, err := svc.Store.AllocatorHistory(ctx, 10)
	check(t, err)
	if len(history) != 2 {
		t.Fatal(history)
	}
}
