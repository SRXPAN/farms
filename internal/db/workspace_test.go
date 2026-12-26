package db

import (
	"context"
	"errors"
	"testing"
	"time"

	"farms/internal/monetize"
)

func TestBrandCodeFromName(t *testing.T) {
	for name, want := range map[string]string{
		"Київ у кадрі": "kyiv_u_kadri", "Field Notes": "field_notes", "  Vice   Pulse — Gaming! ": "vice_pulse_gaming",
		"Юрій Яблуко": "yurii_yabluko", "Під’їзд": "pidizd", "Згурський": "zghurskyi", "Café Zürich 24/7": "cafe_zurich_24_7", "日本": "brand", "...": "brand",
	} {
		if got := SlugFromName(name); got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
	if got := SlugFromName("Дуже довга назва бренду про подорожі та технології майбутнього"); len(got) > maxSlug {
		t.Fatal(got)
	}
	s, _ := openMigratedTestStore(t)
	ctx, now := context.Background(), time.Now()
	for _, want := range []string{"field_notes", "field_notes_2", "field_notes_3"} {
		b, err := s.CreateNamedBrand(ctx, Brand{Name: "Field Notes", Niche: "n", Language: "en-US", MarketCountry: "US"}, now)
		if err != nil || b.Slug != want || b.ID != "brand_"+want {
			t.Fatalf("%+v %v, want %s", b, err, want)
		}
	}
	if _, err := s.CreateNamedBrand(ctx, Brand{Name: "No niche", Language: "en-US", MarketCountry: "US"}, now); err == nil {
		t.Fatal("a brand without a niche was accepted")
	}
}

func TestEnsureTopicNeverDoubles(t *testing.T) {
	s, b := openTopicStore(t)
	ctx, now := context.Background(), time.Now()
	first, created, err := s.EnsureTopic(ctx, b.ID, "  Поліція  GTA ", nil, now)
	if err != nil || !created || first.Query != "Поліція GTA" {
		t.Fatal(first, created, err)
	}
	again, created, err := s.EnsureTopic(ctx, b.ID, "поліція gta", nil, now)
	if err != nil || created || again.ID != first.ID {
		t.Fatal(again, created, err)
	}
	// A renamed topic keeps its ID, and its old name can be used for a new one.
	name := "Інша назва"
	if _, err := s.UpdateTopicDetails(ctx, first.ID, TopicPatch{Query: &name}, now); err != nil {
		t.Fatal(err)
	}
	fresh, created, err := s.EnsureTopic(ctx, b.ID, "Поліція GTA", nil, now)
	if err != nil || !created || fresh.ID == first.ID {
		t.Fatal(fresh, created, err)
	}
	if _, _, err := s.EnsureTopic(ctx, b.ID, "Сто двадцять українських літер у назві теми мають проходити, хоча в байтах це вдвічі більше", nil, now); err != nil {
		t.Fatal(err)
	}
}

func TestRouteInOrderedFormat(t *testing.T) {
	s, b := openTopicStore(t)
	ctx, now := context.Background(), time.Now()
	add := func(platform, handle string) PlatformAccount {
		a, err := s.CreateAccount(ctx, PlatformAccount{BrandID: b.ID, Platform: platform, Handle: handle, MaxPostsPerDay: 3}, now)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	lock := func(id string, sec int) {
		if _, err := s.Writer().Exec("UPDATE platform_accounts SET lock_format_sec=? WHERE id=?", sec, id); err != nil {
			t.Fatal(err)
		}
	}
	one := add("youtube", "@one")
	lock(one.ID, 70)
	if _, err := s.GeoRouteIn(ctx, b.ID, "", "", monetize.Short40, now); !errors.Is(err, ErrFormatLocked) {
		t.Fatal(err)
	}
	two := add("tiktok", "@two")
	lock(two.ID, 40)
	for preset, id := range map[string]string{monetize.Short40: two.ID, monetize.Rewards70: one.ID} {
		r, err := s.GeoRouteIn(ctx, b.ID, "", "", preset, now)
		if err != nil || r.Preset != preset || len(r.Accounts) != 1 || r.Accounts[0] != id {
			t.Fatalf("%s: %+v %v", preset, r, err)
		}
	}
}
