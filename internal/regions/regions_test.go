package regions_test

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
	_ "time/tzdata"

	"farms/internal/regions"
	"farms/internal/sanity"
)

func TestCatalogSeparatesMarketsFromSpeechLocales(t *testing.T) {
	active := map[string]string{"US": "en-US", "UK": "en-GB", "DE": "de-DE", "FR": "fr-FR"}
	planned := map[string]string{"ES": "es-ES", "PL": "pl-PL", "UA": "uk-UA", "JP": "ja-JP"}
	all := regions.All()
	if len(all) != len(active)+len(planned) {
		t.Fatalf("unexpected catalog %+v", all)
	}
	seen := map[string]bool{}
	for _, r := range all {
		if seen[r.Code] {
			t.Fatalf("duplicate region %q", r.Code)
		}
		seen[r.Code] = true
		if _, err := time.LoadLocation(r.Timezone); err != nil {
			t.Errorf("%s timezone: %v", r.Code, err)
		}
		locale, enabled := active[r.Code]
		if enabled {
			if r.Status != "active" || !r.CreatorRewards || r.TikTokSec != 70 {
				t.Errorf("active region defaults %+v", r)
			}
		} else {
			locale = planned[r.Code]
			if r.Status != "planned" || r.CreatorRewards || r.TikTokSec != 40 {
				t.Errorf("planned region defaults %+v", r)
			}
		}
		unit := "words"
		if r.Code == "JP" {
			unit = "chars"
		}
		if locale == "" || r.Locale != locale || r.ShortsSec != 40 || r.LengthUnit != unit {
			t.Errorf("unexpected locale or format %+v", r)
		}
	}
	all[0].Locale = "changed"
	if got, ok := regions.Lookup(all[0].Code); !ok || got.Locale == "changed" {
		t.Fatal("catalog mutation escaped the returned copy")
	}
	for _, code := range []string{"UK", "gb", " Uk "} {
		if r, ok := regions.Lookup(code); !ok || r.Code != "UK" || r.Locale != "en-GB" || r.Timezone != "Europe/London" {
			t.Errorf("%q lookup: %+v", code, r)
		}
	}
	for _, code := range []string{"", "en-GB", "XYZ"} {
		if _, ok := regions.Lookup(code); ok {
			t.Errorf("unexpected market match for %q", code)
		}
	}
}

func TestSpeechLocaleSafetyResources(t *testing.T) {
	gate, err := sanity.LoadDir(filepath.Join("..", "..", "config"))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range regions.All() {
		if r.Code != "JP" && !gate.Supports(r.Locale) {
			t.Errorf("incomplete safety resources for %s", r.Locale)
		}
	}
	fr := sanity.CheckOptions{Language: "fr-FR"}
	got, err := gate.SanitizeAndCheck("À l’école, les élèves ont appris à éviter cette ARNAQUE, même en été.", fr)
	if err != nil || got != "À l’école, les élèves ont appris à éviter cette escroquerie, même en été." {
		t.Fatalf("French accents and whole-word replacement: %q, %v", got, err)
	}
	for _, text := range []string{
		"En tant qu’intelligence artificielle, je peux vous expliquer la situation.",
		"En tant qu'intelligence artificielle, je peux vous expliquer la situation.",
		"Je suis désolée, mais je ne peux pas faire cela.",
		"This is a clear example of English text with no French words.",
		"Сьогодні сонце освітлює тихе місто.",
	} {
		if _, err := gate.SanitizeAndCheck(text, fr); !errors.Is(err, sanity.ErrContentRejected) {
			t.Errorf("expected French gate to reject %q, got %v", text, err)
		}
	}
}
