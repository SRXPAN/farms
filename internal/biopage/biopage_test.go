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
