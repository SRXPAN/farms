package db_test

import (
	"context"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"farms/internal/db"
	"farms/migrations"
)

func i64(v int64) *int64 { return &v }

func TestW3UpgradeCohortsShieldAndEconomics(t *testing.T) {
	ctx := context.Background()
	store, err := db.Open(filepath.Join(t.TempDir(), "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	// Upgrade from pre-W3 schema (< 0010) to full migrations.FS.
	pre := fstest.MapFS{}
	names, err := fs.Glob(migrations.FS, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		if n >= "0010" {
			continue
		}
		raw, err := migrations.FS.ReadFile(n)
		if err != nil {
			t.Fatal(err)
		}
		pre[n] = &fstest.MapFile{Data: raw}
	}
	if err := store.MigrateFS(ctx, pre); err != nil {
		t.Fatal(err)
	}
	if err := store.MigrateFS(ctx, migrations.FS); err != nil {
		t.Fatal(err)
	}
	var broken int
	if err := store.Reader().QueryRow("SELECT count(*) FROM pragma_foreign_key_check").Scan(&broken); err != nil || broken != 0 {
		t.Fatalf("foreign key check broken=%d err=%v", broken, err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	month := now.Format("2006-01")
	old := now.Add(-120 * time.Hour)

	b, err := store.CreateBrand(ctx, db.Brand{Slug: "eco", Name: "Eco", Niche: "tech", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC"}, old)
	if err != nil {
		t.Fatal(err)
	}
	acc, err := store.CreateAccount(ctx, db.PlatformAccount{BrandID: b.ID, Platform: "youtube", Handle: "@eco"}, old)
	if err != nil {
		t.Fatal(err)
	}
	src, _, _ := store.AddOrGetSource(ctx, "https://youtu.be/eco12345678", old)

	// Create 7 public posts (4 baseline + 3 recent) to test cohort_samples + adaptive median Shield.
	slug := strings.Repeat("a", 32)
	clickID := strings.Repeat("b", 32)
	txHash := strings.Repeat("c", 64)
	origin := "https://tracker.example"
	var lastPub string
	for i := range 7 {
		clip, _, _ := store.CreateOrGetClip(ctx, db.SourceClip{SourceID: src.ID, StartMs: int64(i * 1000), EndMs: int64((i + 1) * 1000), RecipeID: "r"}, old)
		v, _, _ := store.CreateOrGetVariant(ctx, db.Variant{ClipID: clip.ID, BrandID: b.ID, RecipeID: "r", Language: "en-US"}, old)
		pubAt := now.Add(-time.Duration(100-i*10) * time.Hour)
		p := db.Publication{VariantID: v.ID, AccountID: acc.ID, Platform: "youtube", ScheduledAt: db.FormatTime(pubAt)}
		if i == 6 {
			p.RedirectSlug = &slug
			p.TrackerOrigin = origin
		}
		pub, _, err := store.CreateOrGetPublication(ctx, p, pubAt)
		if err != nil {
			t.Fatal(err)
		}
		lastPub = pub.ID
		if _, err := store.Writer().Exec(`UPDATE publications SET status='PUBLISHED',studio_visibility='public',published_at=? WHERE id=?`, db.FormatTime(pubAt), pub.ID); err != nil {
			t.Fatal(err)
		}
		views := int64(1000)
		if i >= 4 {
			views = 50 // below median/4 = 250
		}
		if err := store.SaveMetric(ctx, pub.ID, db.Metric{Views: i64(views)}, nil, pubAt.Add(24*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}

	// Immutable publication_snapshot trigger must abort UPDATE.
	if _, err := store.Writer().Exec(`UPDATE publication_snapshot SET hook='tampered' WHERE publication_id=?`, lastPub); err == nil {
		t.Fatal("expected immutable_parameters trigger to reject UPDATE")
	}

	// Owner observation overrides extractor in cohort_samples for same 24h bucket.
	var pubAtStr string
	_ = store.Reader().QueryRow("SELECT published_at FROM publications WHERE id=?", lastPub).Scan(&pubAtStr)
	pubAt, _ := db.ParseTime(pubAtStr)
	if err := store.ImportMetric(ctx, lastPub, db.Metric{Views: i64(55), RetentionBP: i64(6450), Subscribers: i64(3)}, pubAt.Add(24*time.Hour+5*time.Minute)); err != nil {
		t.Fatalf("ImportMetric: %v", err)
	}
	var ownerViews int64
	if err := store.Reader().QueryRow(`SELECT m.views FROM cohort_samples c JOIN publication_metrics m ON m.id=c.metric_id WHERE c.publication_id=? AND c.hours=24`, lastPub).Scan(&ownerViews); err != nil || ownerViews != 55 {
		t.Fatalf("expected owner observation (55) to win 24h cohort, got %d err=%v", ownerViews, err)
	}

	// Adaptive Shield should trip COOLDOWN after 3 consecutive low 24h readings vs median=1000.
	triggered, err := store.CheckHealth(ctx, acc.ID, 50, now)
	if err != nil || len(triggered) != 3 {
		t.Fatalf("CheckHealth: triggered=%v err=%v", triggered, err)
	}
	h, _ := store.Health(ctx, acc.ID)
	if len(h) != 1 || h[0].Status != "COOLDOWN" {
		t.Fatalf("expected COOLDOWN, got %+v", h)
	}

	// Mirror tracker click + conversion, record priced & unpriced LLM usage, check budget & P&L.
	evTime := now.Add(-time.Minute).Format(time.RFC3339Nano)
	if err := store.MirrorPage(ctx, origin, 0, []db.TrackerEvent{
		{Seq: 1, Slug: slug, Kind: "click", Click: clickID, Tx: clickID, Cents: 0, At: evTime},
		{Seq: 2, Slug: slug, Kind: "conversion", Status: "approved", Click: clickID, Tx: txHash, Cents: 2500, At: evTime},
	}, false, now); err != nil {
		t.Fatalf("MirrorPage: %v", err)
	}
	if err := store.RecordUsage(ctx, db.Usage{At: now, Brands: []string{b.ID}, Model: "gemini-2.5-flash", Input: i64(1000), Output: i64(500), Micro: i64(500000), Success: true}); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordUsage(ctx, db.Usage{At: now, Brands: []string{b.ID}, Model: "unknown-model", Input: i64(100), Output: i64(50), Success: true}); err != nil {
		t.Fatal(err)
	}
	// Unknown charge must block CheckBudget and leave Profit nil.
	if err := store.CheckBudget(ctx, now, 10_000_000); err == nil {
		t.Fatal("expected CheckBudget error while unknown API cost exists")
	}
	if err := store.SetRate(ctx, acc.ID, month, 1000, 500); err != nil {
		t.Fatal(err)
	}
	if err := store.BookRevenue(ctx, acc.ID, month, "yt_payout_1", 1500); err != nil {
		t.Fatal(err)
	}
	econ, err := store.Economics(ctx, month, now)
	if err != nil || len(econ.Unpriced) != 1 || econ.Accounts[0].Profit != nil {
		t.Fatalf("expected 1 unpriced charge and nil profit before settlement: %+v err=%v", econ, err)
	}
	if err := store.SettleUsage(ctx, econ.Unpriced[0].ID, 500000); err != nil {
		t.Fatalf("SettleUsage: %v", err)
	}
	econ, err = store.Economics(ctx, month, now)
	if err != nil || econ.Unknown != 0 || econ.Accounts[0].Profit == nil {
		t.Fatalf("expected settled P&L: %+v err=%v", econ, err)
	}
	// Revenue = ($25 CPA + $15 payout) = $40 = 40_000_000 micro; Cost = ($10 proxy + $5 fixed + $1 API) = $16 = 16_000_000 micro; Profit = 24_000_000 micro.
	if *econ.Accounts[0].Profit != 24_000_000 || econ.Accounts[0].Clicks != 1 || econ.Accounts[0].Conversions != 1 {
		t.Fatalf("unexpected P&L math: %+v", econ.Accounts[0])
	}
}
