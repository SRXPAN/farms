package db_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/db"
	"farms/migrations"
)

func TestBrandOffersCRUDAndValidation(t *testing.T) {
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
	b, err := store.CreateBrand(ctx, db.Brand{Slug: "bio", Name: "Bio", Niche: "tech", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC"}, now)
	if err != nil {
		t.Fatal(err)
	}

	for _, bad := range []db.BrandOffer{
		{BrandID: "missing!", Title: "VPN", URL: "https://example.com"},
		{BrandID: b.ID, Title: "   ", URL: "https://example.com"},
		{BrandID: b.ID, Title: strings.Repeat("a", 81), URL: "https://example.com"},
		{BrandID: b.ID, Title: "HTTP", URL: "http://example.com"},
		{BrandID: b.ID, Title: "NoHost", URL: "https:///path"},
		{BrandID: b.ID, Title: "Creds", URL: "https://user:pass@example.com"},
	} {
		if _, err := store.AddBrandOffer(ctx, bad, now); err == nil {
			t.Fatalf("expected validation error for %+v", bad)
		}
	}

	// Non-ASCII 80-rune title must be accepted.
	o1, err := store.AddBrandOffer(ctx, db.BrandOffer{
		BrandID:     b.ID,
		Title:       strings.Repeat("ї", 80),
		Description: "Best deal",
		URL:         "https://example.com/vpn?ref=bio",
		Badge:       "TOP",
		SortOrder:   2,
		Active:      true,
	}, now)
	if err != nil {
		t.Fatalf("AddBrandOffer 80-rune title: %v", err)
	}
	o2, err := store.AddBrandOffer(ctx, db.BrandOffer{
		BrandID:   b.ID,
		Title:     "Primary Tool",
		URL:       "https://example.com/tool",
		SortOrder: 1,
		Active:    true,
	}, now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}

	all, err := store.ListBrandOffers(ctx, b.ID, false)
	if err != nil || len(all) != 2 || all[0].ID != o2.ID || all[1].ID != o1.ID {
		t.Fatalf("expected sort_order ordering [o2, o1], got %+v err=%v", all, err)
	}

	if err := store.UpdateBrandOfferActive(ctx, o2.ID, false, now.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
	activeOnly, err := store.ListBrandOffers(ctx, b.ID, true)
	if err != nil || len(activeOnly) != 1 || activeOnly[0].ID != o1.ID {
		t.Fatalf("ListBrandOffers activeOnly: %+v err=%v", activeOnly, err)
	}

	if err := store.DeleteBrandOffer(ctx, o1.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteBrandOffer(ctx, o1.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("expected sql.ErrNoRows on missing delete, got %v", err)
	}
}
