package db

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func TestChannelsAddedAtTheSameMomentGetDifferentIDs(t *testing.T) {
	ctx := context.Background()
	store, _ := openMigratedTestStore(t)
	now := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	brand, err := store.CreateBrand(ctx, Brand{Slug: "twin", Name: "Twin", Niche: "Tech", Language: "en", MarketCountry: "US", Status: "ACTIVE"}, now)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for i := range 5 {
		acc, err := store.RegisterAccount(ctx, PlatformAccount{BrandID: brand.ID, Platform: "youtube", Handle: fmt.Sprintf("@twin%d", i)}, now)
		if err != nil {
			t.Fatal(i, err)
		}
		ids[acc.ID] = true
	}
	if len(ids) != 5 {
		t.Fatalf("ids: %v", ids)
	}
	own := PlatformAccount{ID: "acc_own", BrandID: brand.ID, Platform: "youtube", Handle: "@own"}
	if _, err := store.RegisterAccount(ctx, own, now); err != nil {
		t.Fatal(err)
	}
	own.Handle = "@own2"
	if _, err := store.RegisterAccount(ctx, own, now); err == nil {
		t.Fatal("an explicit id must not be replaced")
	}
}
