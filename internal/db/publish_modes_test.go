package db

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestOfficialAPIModeIsConfiguredListedAndLeft(t *testing.T) {
	store, b := openTopicStore(t)
	ctx, now := context.Background(), time.Now()
	acc, err := store.CreateAccount(ctx, PlatformAccount{BrandID: b.ID, Platform: "instagram", Handle: "@meta"}, now)
	if err != nil {
		t.Fatal(err)
	}
	mode := func() PublisherAccount {
		t.Helper()
		a, err := store.PublisherAccount(ctx, acc.ID)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	if err := store.ConfigurePublisher(ctx, acc.ID, PublisherSettings{Mode: "official_api", Visibility: "public"}); err != nil {
		t.Fatal(err)
	}
	if a := mode(); a.Mode != "official_api" || a.ExecutionMode != "official_api" || a.Session != "ACTIVE" || a.Visibility != "public" {
		t.Fatalf("official_api not applied: %+v", a)
	}
	for name, bad := range map[string]PublisherSettings{
		"private post": {Mode: "official_api", Visibility: "private"},
		"with a proxy": {Mode: "official_api", Visibility: "public", ProxyKey: "PROXY_1"},
	} {
		if err := store.ConfigurePublisher(ctx, acc.ID, bad); err == nil {
			t.Errorf("%s must be rejected", name)
		}
	}
	if err := (&PublisherSettings{Mode: "official_api", Visibility: "public"}).Validate("youtube"); err == nil {
		t.Error("youtube has no Meta API")
	}
	// Leaving the API restores the manual route, otherwise the channel would stay invisible to the Outbox.
	if err := store.ConfigurePublisher(ctx, acc.ID, PublisherSettings{Mode: "manual_outbox"}); err != nil {
		t.Fatal(err)
	}
	if a := mode(); a.Mode != "manual_outbox" || a.ExecutionMode != "manual_outbox" {
		t.Fatalf("manual route not restored: %+v", a)
	}
}

func TestBrowserAccountGetsThePublisherProfileFolder(t *testing.T) {
	store, b := openTopicStore(t)
	acc, err := store.CreateAccount(context.Background(), PlatformAccount{BrandID: b.ID, Platform: "youtube", Handle: "@p", ExecutionMode: "browser"}, time.Now())
	if err != nil || acc.ProfileDir != "data/profiles/"+acc.ID {
		t.Fatalf("profile dir %q %v", acc.ProfileDir, err)
	}
}

func TestSaveReplicationRuleGuardsCostAndBrands(t *testing.T) {
	store, b := openTopicStore(t)
	ctx, now := context.Background(), time.Now()
	other, err := store.CreateBrand(ctx, Brand{Slug: "c", Name: "C", Niche: "games", Language: "de-DE", MarketCountry: "DE", TargetTimezone: "UTC"}, now)
	if err != nil {
		t.Fatal(err)
	}
	good := ReplicationRule{SourceBrandID: b.ID, TargetBrandID: other.ID, MinViews24h: 5000, MinViews48h: 10000, Enabled: true}
	first, err := store.SaveReplicationRule(ctx, good, now)
	if err != nil {
		t.Fatal(err)
	}
	good.Enabled, good.MinViews24h = false, 700
	again, err := store.SaveReplicationRule(ctx, good, now)
	if err != nil || again.ID != first.ID || again.Enabled || again.MinViews24h != 700 {
		t.Fatalf("one pair keeps one rule: %+v %v", again, err)
	}
	for name, mutate := range map[string]func(*ReplicationRule){
		"zero threshold clones everything": func(r *ReplicationRule) { r.MinViews24h = 0 },
		"unknown brand":                    func(r *ReplicationRule) { r.TargetBrandID = "brand_nope" },
		"same brand":                       func(r *ReplicationRule) { r.TargetBrandID = r.SourceBrandID },
	} {
		bad := good
		mutate(&bad)
		if _, err := store.SaveReplicationRule(ctx, bad, now); err == nil {
			t.Errorf("%s must be rejected", name)
		}
	}
}

// One Meta account is connected, so the channel of a second brand would publish on the page of the first one.
func TestOfficialAPIServesOneChannelOfAPlatform(t *testing.T) {
	store, first := openTopicStore(t)
	ctx, now := context.Background(), time.Now()
	second, err := store.CreateBrand(ctx, Brand{Name: "Друга", Slug: "second", Niche: "tech", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC"}, now)
	if err != nil {
		t.Fatal(err)
	}
	add := func(brand, platform, handle string) string {
		t.Helper()
		acc, err := store.CreateAccount(ctx, PlatformAccount{BrandID: brand, Platform: platform, Handle: handle}, now)
		if err != nil {
			t.Fatal(err)
		}
		return acc.ID
	}
	one, two, threads := add(first.ID, "instagram", "@one"), add(second.ID, "instagram", "@two"), add(second.ID, "threads", "@two")
	official := PublisherSettings{Mode: "official_api", Visibility: "public"}
	if err := store.ConfigurePublisher(ctx, one, official); err != nil {
		t.Fatal(err)
	}
	if err := store.ConfigurePublisher(ctx, one, official); err != nil {
		t.Fatal("той самий канал можна зберегти знову", err)
	}
	if err := store.ConfigurePublisher(ctx, threads, official); err != nil {
		t.Fatal("інша платформа має свій акаунт", err)
	}
	if err := store.ConfigurePublisher(ctx, two, official); !errors.Is(err, ErrOfficialTaken) {
		t.Fatal("другий бренд отримав чужий акаунт", err)
	}
	if a, err := store.PublisherAccount(ctx, two); err != nil || a.Mode == "official_api" {
		t.Fatal(a.Mode, err)
	}
	if err := store.ConfigurePublisher(ctx, one, PublisherSettings{Mode: "manual_outbox"}); err != nil {
		t.Fatal(err)
	}
	if err := store.ConfigurePublisher(ctx, two, official); err != nil {
		t.Fatal("після звільнення сервіс доступний", err)
	}
	if err := store.OnlyOfficial(ctx, "instagram", two); err != nil {
		t.Fatal(err)
	}
}
