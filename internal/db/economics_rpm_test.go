package db_test

import (
	"context"
	"encoding/json"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/db"
	"farms/migrations"
)

func TestEconomicsViewsAndRPM(t *testing.T) {
	ctx := context.Background()
	store, err := db.Open(filepath.Join(t.TempDir(), "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.MigrateFS(ctx, migrations.FS); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	month := now.Format("2006-01")

	b, err := store.CreateBrand(ctx, db.Brand{Slug: "rpm", Name: "RPM", Niche: "tech", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC"}, now)
	if err != nil {
		t.Fatal(err)
	}
	accViews, err := store.CreateAccount(ctx, db.PlatformAccount{BrandID: b.ID, Platform: "youtube", Handle: "@rpm_views"}, now)
	if err != nil {
		t.Fatal(err)
	}
	accZero, err := store.CreateAccount(ctx, db.PlatformAccount{BrandID: b.ID, Platform: "tiktok", Handle: "@rpm_zero"}, now)
	if err != nil {
		t.Fatal(err)
	}

	src, _, _ := store.AddOrGetSource(ctx, "https://youtu.be/rpm12345678", now)
	pubInMonth := func(idx int, accID string, vis string, pubAt time.Time, slug string) db.Publication {
		clip, _, _ := store.CreateOrGetClip(ctx, db.SourceClip{SourceID: src.ID, StartMs: int64(idx * 1000), EndMs: int64((idx + 1) * 1000), RecipeID: "r"}, now)
		v, _, _ := store.CreateOrGetVariant(ctx, db.Variant{ClipID: clip.ID, BrandID: b.ID, RecipeID: "r", Language: "en-US"}, now)
		p := db.Publication{VariantID: v.ID, AccountID: accID, Platform: "youtube", ScheduledAt: db.FormatTime(pubAt)}
		if slug != "" {
			p.RedirectSlug = &slug
			p.TrackerOrigin = "https://tracker.example"
		}
		pub, _, err := store.CreateOrGetPublication(ctx, p, pubAt)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := store.Writer().Exec(`UPDATE publications SET status='PUBLISHED',studio_visibility=?,published_at=? WHERE id=?`, vis, db.FormatTime(pubAt), pub.ID); err != nil {
			t.Fatal(err)
		}
		return pub
	}

	slug := strings.Repeat("d", 32)
	clickID := strings.Repeat("e", 32)
	txHash := strings.Repeat("f", 64)

	// Two public posts in current month (12,000 + 8,000 = 20,000 latest views), plus one private and one previous-month post.
	p1 := pubInMonth(1, accViews.ID, "public", now.Add(-48*time.Hour), slug)
	p2 := pubInMonth(2, accViews.ID, "public", now.Add(-24*time.Hour), "")
	pPriv := pubInMonth(3, accViews.ID, "private", now.Add(-24*time.Hour), "")
	pPrev := pubInMonth(4, accViews.ID, "public", now.AddDate(0, -1, 0), "")
	_ = pPriv

	// Earlier reading 1,000 superseded by 12,000; manual click-only (views=NULL) must not hide 12,000.
	if err := store.SaveMetric(ctx, p1.ID, db.Metric{Views: i64(1000)}, nil, now.Add(-40*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveMetric(ctx, p1.ID, db.Metric{Views: i64(12000)}, nil, now.Add(-12*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveMetric(ctx, p2.ID, db.Metric{Views: i64(8000)}, nil, now.Add(-2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveMetric(ctx, p2.ID, db.Metric{}, i64(5), now.Add(-1*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveMetric(ctx, pPrev.ID, db.Metric{Views: i64(99000)}, nil, now.AddDate(0, -1, 1)); err != nil {
		t.Fatal(err)
	}

	evTime := now.Add(-1 * time.Hour).Format(time.RFC3339Nano)
	if err := store.MirrorPage(ctx, "https://tracker.example", 0, []db.TrackerEvent{
		{Seq: 1, Slug: slug, Kind: "click", Click: clickID, Tx: clickID, Cents: 0, At: evTime},
		{Seq: 2, Slug: slug, Kind: "conversion", Status: "approved", Click: clickID, Tx: txHash, Cents: 2500, At: evTime},
	}, false, now); err != nil {
		t.Fatal(err)
	}
	if err := store.BookRevenue(ctx, accViews.ID, month, "yt_rpm_1", 1500); err != nil {
		t.Fatal(err)
	}
	// accZero has 0 views -> RPM must be nil even if payout exists.
	if err := store.BookRevenue(ctx, accZero.ID, month, "tt_rpm_1", 1000); err != nil {
		t.Fatal(err)
	}

	econ, err := store.Economics(ctx, month, now)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]db.ChannelPL{}
	for _, a := range econ.Accounts {
		byID[a.ID] = a
	}

	gotViews := byID[accViews.ID]
	// Total revenue = $25.00 + $15.00 = $40.00 across 20,000 views => RPM = $2.00.
	if gotViews.Views != 20000 || gotViews.RPM == nil || math.Abs(*gotViews.RPM-2.0) > 1e-9 {
		t.Fatalf("unexpected views/RPM: %+v", gotViews)
	}
	raw, err := json.Marshal(gotViews)
	if err != nil || !strings.Contains(string(raw), `"rpm_usd":2`) || !strings.Contains(string(raw), `"views":20000`) {
		t.Fatalf("unexpected JSON tags: %s err=%v", string(raw), err)
	}

	gotZero := byID[accZero.ID]
	if gotZero.Views != 0 || gotZero.RPM != nil {
		t.Fatalf("expected Views=0 and nil RPM for zero-view account, got %+v", gotZero)
	}
}
