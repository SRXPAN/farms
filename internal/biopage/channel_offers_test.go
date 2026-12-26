package biopage_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"farms/internal/biopage"
	"farms/internal/db"
)

// Only the offer a video really promoted gets that video's tracked link. The other buttons keep
// their own address with the brand's tags.
func TestChannelTrackingLinkBelongsToOneOffer(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	root := t.TempDir()
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	brand, err := store.CreateBrand(ctx, db.Brand{Slug: "multi", Name: "Multi", Niche: "Tech", Language: "en", MarketCountry: "US", Status: "ACTIVE"}, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range []db.BrandOffer{
		{ID: "off_a", Title: "A", URL: "https://shop.example.com/a?ref=1"},
		{ID: "off_b", Title: "B", URL: "https://shop.example.com/b?ref=1"},
	} {
		o.BrandID, o.Active = brand.ID, true
		if _, err := store.AddBrandOffer(ctx, o, now); err != nil {
			t.Fatal(err)
		}
	}
	const track = "https://go.example.com/r/one"
	const utm = "&amp;utm_source=youtube&amp;utm_campaign=multi&amp;utm_content="
	brandA, brandB := "https://shop.example.com/a?ref=1"+utm+"off_a", "https://shop.example.com/b?ref=1"+utm+"off_b"
	for _, tc := range []struct{ id, tracking, resolved, source, a, b string }{
		{"one", track, "https://shop.example.com/b?ref=1&utm_source=youtube&utm_campaign=topic&utm_content=x", "tracking_url", brandA, track},
		{"other", track, "https://client.example.com/app?utm_source=youtube&utm_campaign=acme&utm_content=x", "brand_offer", brandA, brandB},
		{"untracked", "", "https://shop.example.com/b?ref=1&utm_source=youtube&utm_campaign=topic&utm_content=x", "variant_id",
			brandA, "https://shop.example.com/b?ref=1" + utm + "var_untracked"},
	} {
		acc := "acc_" + tc.id
		if _, err := store.Writer().Exec(`INSERT INTO platform_accounts(id, brand_id, platform, handle, execution_mode, account_status, publish_mode, created_at, updated_at)
VALUES(?1, ?2, 'youtube', ?1, 'manual_outbox', 'ACTIVE', 'manual_outbox', ?3, ?3)`, acc, brand.ID, db.FormatTime(now)); err != nil {
			t.Fatal(err)
		}
		variant := seedPubForAttr(t, store, brand.ID, acc, "youtube", tc.id, "PUBLISHED", tc.tracking, db.FormatTime(now))
		if _, err := store.Writer().Exec(`UPDATE variants SET resolved_offer_url=? WHERE id=?`, tc.resolved, variant); err != nil {
			t.Fatal(err)
		}
		res, err := biopage.BuildChannel(ctx, store, root, acc)
		if err != nil || res.AttrSource != tc.source || res.OffersCount != 2 {
			t.Fatal(tc.id, res, err)
		}
		raw, err := os.ReadFile(res.Path)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{tc.a, tc.b} {
			if strings.Count(string(raw), `href="`+want+`"`) != 1 {
				t.Fatalf("%s: want exactly one %s in\n%s", tc.id, want, raw)
			}
		}
	}
}
