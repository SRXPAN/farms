package biopage_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/biopage"
	"farms/internal/db"
	"farms/migrations"
)

func openTestStore(t *testing.T) *db.Store {
	t.Helper()
	store, err := db.Open(filepath.Join(t.TempDir(), "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := store.MigrateFS(context.Background(), migrations.FS); err != nil {
		t.Fatal(err)
	}
	return store
}

func TestBuildOffersXSSHTTPSAndAtomic(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	root := t.TempDir()
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)

	brand, err := store.CreateBrand(ctx, db.Brand{
		Slug:          "cyber_deals",
		Name:          `Tech <script>alert(1)</script> Hub`,
		Niche:         "AI & Gadgets",
		Language:      "en-US",
		MarketCountry: "US",
		OfferURL:      "https://fallback.example.com/root",
		CTAText:       "Fallback CTA",
	}, now)
	if err != nil {
		t.Fatal(err)
	}

	activeOffer, err := store.AddBrandOffer(ctx, db.BrandOffer{
		ID:          "off_main",
		BrandID:     brand.ID,
		Title:       `Deal <script>alert(1)</script> "One"`,
		Description: `Desc <img src=x onerror=alert(1)>`,
		URL:         "https://partner.example.com/go?aff=42",
		Badge:       "HOT",
		SortOrder:   1,
		Active:      true,
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddBrandOffer(ctx, db.BrandOffer{
		ID:        "off_hidden",
		BrandID:   brand.ID,
		Title:     "Inactive Offer",
		URL:       "https://partner.example.com/inactive",
		SortOrder: 2,
		Active:    false,
	}, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}

	// Inject a non-HTTPS row directly to ensure Build skips invalid non-HTTPS URLs safely.
	ts := db.FormatTime(now)
	if _, err := store.Writer().ExecContext(ctx, `
INSERT INTO brand_offers(id, brand_id, title, description, url, badge, sort_order, active, created_at, updated_at)
VALUES('off_http', ?, 'Unsafe HTTP', 'Should skip', 'http://insecure.example.com/p', '', 3, 1, ?, ?)`,
		brand.ID, ts, ts); err != nil {
		t.Fatal(err)
	}

	res, err := biopage.Build(ctx, store, root, brand.ID)
	if err != nil {
		t.Fatalf("Build failed: %v", err)
	}
	wantPath := filepath.Join(root, "data", "bio_pages", brand.Slug, "index.html")
	if res.Path != wantPath {
		t.Fatalf("got path %q, want %q", res.Path, wantPath)
	}
	if res.OffersCount != 1 {
		t.Fatalf("got OffersCount=%d, want 1", res.OffersCount)
	}

	entries, err := os.ReadDir(filepath.Dir(wantPath))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "index.html" {
		t.Fatalf("unexpected files in bio_pages dir (leftover .part?): %+v", entries)
	}

	raw, err := os.ReadFile(wantPath)
	if err != nil {
		t.Fatal(err)
	}
	html := string(raw)

	for _, forbidden := range []string{
		"<script",
		"cdn.",
		"fonts.googleapis",
		"Inactive Offer",
		"insecure.example.com",
		"fallback.example.com",
		"onclick=",
		"style=",
	} {
		if strings.Contains(strings.ToLower(html), strings.ToLower(forbidden)) {
			t.Fatalf("HTML unexpectedly contains %q:\n%s", forbidden, html)
		}
	}

	for _, required := range []string{
		`class="links-nav"`,
		`target="_blank" rel="noopener noreferrer sponsored"`,
		`<svg width="16" height="16"`,
		`prefers-reduced-motion: reduce`,
		"&lt;script&gt;alert(1)&lt;/script&gt;",
		"&lt;img src=x onerror=alert(1)&gt;",
	} {
		if !strings.Contains(html, required) {
			t.Fatalf("expected %q in HTML:\n%s", required, html)
		}
	}
	wantURL := "https://partner.example.com/go?aff=42&amp;utm_source=biopage&amp;utm_campaign=" + brand.Slug + "&amp;utm_content=" + activeOffer.ID
	if !strings.Contains(html, wantURL) {
		t.Fatalf("expected tagged HTTPS URL %q in HTML:\n%s", wantURL, html)
	}
}

func TestBuildFallbackOfferURLAndBuildAll(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	root := t.TempDir()
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)

	bFallback, err := store.CreateBrand(ctx, db.Brand{
		Slug:          "alpha_brand",
		Name:          "Alpha Brand",
		Niche:         "Finance",
		Language:      "uk",
		MarketCountry: "UA",
		OfferURL:      "https://alpha.example.com/join",
		Status:        "ACTIVE",
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateBrand(ctx, db.Brand{
		Slug:          "empty_active",
		Name:          "Empty Active",
		Niche:         "Tech",
		Language:      "en",
		MarketCountry: "US",
		Status:        "ACTIVE",
	}, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateBrand(ctx, db.Brand{
		Slug:          "paused_brand",
		Name:          "Paused Brand",
		Niche:         "Tech",
		Language:      "en",
		MarketCountry: "US",
		OfferURL:      "https://paused.example.com",
		Status:        "PAUSED",
	}, now.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}

	results, err := biopage.BuildAll(ctx, store, root)
	if err != nil {
		t.Fatalf("BuildAll failed: %v", err)
	}
	if len(results) != 1 || results[0].BrandID != bFallback.ID || results[0].OffersCount != 1 {
		t.Fatalf("unexpected BuildAll results: %+v", results)
	}

	raw, err := os.ReadFile(results[0].Path)
	if err != nil {
		t.Fatal(err)
	}
	html := string(raw)
	if !strings.Contains(html, "Перейти") {
		t.Fatalf("expected default fallback CTA text in HTML:\n%s", html)
	}
	wantURL := "https://alpha.example.com/join?utm_source=biopage&amp;utm_campaign=alpha_brand&amp;utm_content=brand_default"
	if !strings.Contains(html, wantURL) {
		t.Fatalf("expected fallback UTM URL %q in HTML:\n%s", wantURL, html)
	}

	if _, err := biopage.Build(ctx, store, root, "../bad"); err == nil {
		t.Fatal("expected error for invalid brand_id")
	}
}

func seedPubForAttr(t *testing.T, store *db.Store, brandID, accID, platform, suffix, status, trackingURL, ts string) string {
	t.Helper()
	srcID := "src_" + suffix
	clipID := "clip_" + suffix
	varID := "var_" + suffix
	pubID := "pub_" + suffix
	exec := func(q string, args ...any) {
		if _, err := store.Writer().Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO sources(id, url, origin_platform, external_id, title, source_type, triage_json, status, created_at, updated_at)
VALUES(?, ?, 'topic', ?, 'Title', 'topic', '{}', 'CLIPPED', ?, ?) ON CONFLICT DO NOTHING`, srcID, "topic://"+suffix, suffix, ts, ts)
	exec(`INSERT INTO source_clips(id, source_id, start_ms, end_ms, recipe_id, status, created_at, updated_at)
VALUES(?, ?, 1000, 2000, 'topic_autopilot', 'READY', ?, ?)`, clipID, srcID, ts, ts)
	exec(`INSERT INTO variants(id, clip_id, brand_id, recipe_id, language, status, created_at, updated_at)
VALUES(?, ?, ?, 'topic_autopilot', 'en', 'READY', ?, ?)`, varID, clipID, brandID, ts, ts)
	exec(`INSERT INTO publications(id, variant_id, account_id, platform, scheduled_at, published_at, status, tracking_url, created_at, updated_at)
VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, pubID, varID, accID, platform, ts, ts, status, trackingURL, ts, ts)
	return varID
}

func TestBuildChannelAttributionModesAndBuildIntegration(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	root := t.TempDir()
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)

	brand, err := store.CreateBrand(ctx, db.Brand{
		Slug:          "attr_brand",
		Name:          "Attr Brand",
		Niche:         "Tech",
		Language:      "en",
		MarketCountry: "US",
		Status:        "ACTIVE",
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	offer, err := store.AddBrandOffer(ctx, db.BrandOffer{
		ID:      "off_attr_1",
		BrandID: brand.ID,
		Title:   "Main Tool",
		URL:     "https://offer.example.com/buy?ref=1",
		Active:  true,
	}, now)
	if err != nil {
		t.Fatal(err)
	}

	addAcc := func(id, platform, handle, status string) {
		ts := db.FormatTime(now)
		if _, err := store.Writer().ExecContext(ctx, `
INSERT INTO platform_accounts(id, brand_id, platform, handle, execution_mode, account_status, publish_mode, created_at, updated_at)
VALUES(?, ?, ?, ?, 'manual_outbox', ?, 'manual_outbox', ?, ?)`, id, brand.ID, platform, handle, status, ts, ts); err != nil {
			t.Fatal(err)
		}
	}
	addAcc("acc_track", "youtube", "@track_yt", "ACTIVE")
	addAcc("acc_var", "tiktok", "@var_tt", "ACTIVE")
	addAcc("acc_none", "instagram", "@none_ig", "ACTIVE")
	addAcc("acc_warm", "youtube", "@warm_yt", "WARMING_UP")

	// Case 1: PUBLISHED tracking_url wins even over newer DRAFT_UPLOADED without tracking_url.
	seedPubForAttr(t, store, brand.ID, "acc_track", "youtube", "c1_pub", "PUBLISHED",
		"https://go.example.com/t/sig123", db.FormatTime(now))
	seedPubForAttr(t, store, brand.ID, "acc_track", "youtube", "c1_draft", "DRAFT_UPLOADED",
		"", db.FormatTime(now.Add(time.Minute)))

	if _, err := store.Writer().Exec(`UPDATE variants SET resolved_offer_url=? WHERE id='var_c1_pub'`,
		"https://offer.example.com/buy?ref=1&utm_source=youtube&utm_campaign=t&utm_content=var_c1_pub"); err != nil {
		t.Fatal(err)
	}

	// Case 2: No tracking_url -> falls back to variant_id UTM tagging.
	varID := seedPubForAttr(t, store, brand.ID, "acc_var", "tiktok", "c2_exp", "EXPORTED",
		"http://insecure.example.com/bad", db.FormatTime(now))

	// Case 3: 0 publications -> falls back to offer ID UTM tagging.
	res1, err := biopage.BuildChannel(ctx, store, root, "acc_track")
	if err != nil {
		t.Fatal(err)
	}
	want1 := filepath.Join(root, "data", "bio_pages", brand.Slug, "channels", "acc_track", "index.html")
	if res1.Path != want1 || res1.AttrSource != "tracking_url" || res1.OffersCount != 1 {
		t.Fatalf("case 1 mismatch: %+v", res1)
	}
	raw1, err := os.ReadFile(want1)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw1), `href="https://go.example.com/t/sig123"`) {
		t.Fatalf("expected tracking_url in channel 1 HTML:\n%s", raw1)
	}

	res2, err := biopage.BuildChannel(ctx, store, root, "acc_var")
	if err != nil {
		t.Fatal(err)
	}
	if res2.AttrSource != "variant_id" {
		t.Fatalf("case 2 AttrSource=%q, want variant_id", res2.AttrSource)
	}
	raw2, err := os.ReadFile(res2.Path)
	if err != nil {
		t.Fatal(err)
	}
	wantURL2 := "https://offer.example.com/buy?ref=1&amp;utm_source=tiktok&amp;utm_campaign=attr_brand&amp;utm_content=" + varID
	if !strings.Contains(string(raw2), wantURL2) {
		t.Fatalf("expected variant UTM URL %q in HTML:\n%s", wantURL2, raw2)
	}

	res3, err := biopage.BuildChannel(ctx, store, root, "acc_none")
	if err != nil {
		t.Fatal(err)
	}
	if res3.AttrSource != "brand_offer" {
		t.Fatalf("case 3 AttrSource=%q, want brand_offer", res3.AttrSource)
	}
	raw3, err := os.ReadFile(res3.Path)
	if err != nil {
		t.Fatal(err)
	}
	wantURL3 := "https://offer.example.com/buy?ref=1&amp;utm_source=instagram&amp;utm_campaign=attr_brand&amp;utm_content=" + offer.ID
	if !strings.Contains(string(raw3), wantURL3) {
		t.Fatalf("expected offer UTM URL %q in HTML:\n%s", wantURL3, raw3)
	}

	// Build brand must also rebuild active channels only (3 active, skipping WARMING_UP).
	brandRes, err := biopage.Build(ctx, store, root, brand.ID)
	if err != nil {
		t.Fatal(err)
	}
	if brandRes.ChannelsBuilt != 3 {
		t.Fatalf("got ChannelsBuilt=%d, want 3", brandRes.ChannelsBuilt)
	}
	warmPath := filepath.Join(root, "data", "bio_pages", brand.Slug, "channels", "acc_warm", "index.html")
	if _, err := os.Stat(warmPath); !os.IsNotExist(err) {
		t.Fatalf("warming channel bio page should not be built, err=%v", err)
	}
	if _, err := biopage.BuildChannel(ctx, store, root, "../bad"); err == nil {
		t.Fatal("expected error for invalid account_id")
	}
}
