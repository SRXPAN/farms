package monetize

import (
	"strings"
	"testing"
)

func TestRotation(t *testing.T) {
	var got []int
	for slot := range 15 {
		if CarriesCTA(CTARatio, slot) {
			got = append(got, slot)
		}
		if !CarriesCTA(CTAAlways, slot) || CarriesCTA(CTAOff, slot) || CarriesCTA("", slot) {
			t.Fatal(slot)
		}
	}
	if len(got) != 3 || got[0] != 4 || got[1] != 9 || got[2] != 14 {
		t.Fatalf("expected four organic videos before each CTA, got %v", got)
	}
}

func TestPresets(t *testing.T) {
	for _, id := range []string{Short40, Rewards70} {
		p := PresetFor(id)
		if p.ID != id || p.AcceptMinWords > p.MinWords || p.AcceptMaxWords < p.MaxWords || p.AcceptMinScenes > p.MinScenes ||
			p.AcceptMaxScenes < p.MaxScenes || p.MinShots < p.AcceptMinScenes || p.MinVoiceSec < p.MinVideoSec || p.MaxVoiceSec > p.MaxVideoSec {
			t.Errorf("inconsistent limits %+v", p)
		}
	}
	if r := PresetFor(Rewards70); r.MinVideoSec < 61 || r.MinVoiceSec <= 61 || r.AcceptMinWords < 175 {
		t.Errorf("the rewards preset must stay above a minute: %+v", r)
	}
	if PresetFor("").ID != Short40 {
		t.Error("short_40s is the default")
	}
}

func TestPolicyValidate(t *testing.T) {
	full := Policy{Rewards70, CTARatio, ApproveQC}
	if full.Validate(false) != nil || (Policy{}).Validate(true) != nil {
		t.Error("valid policy rejected")
	}
	if (Policy{}).Validate(false) == nil || (Policy{"90s", CTAOff, ApproveQC}).Validate(true) == nil {
		t.Error("invalid policy accepted")
	}
}

func TestOfferURL(t *testing.T) {
	got, err := OfferURL("https://shop.example/a?ref={clickid}&utm_source=old#buy", "tiktok", Slug("GTA 6: Нова мапа"), "var_1")
	want := "https://shop.example/a?ref={clickid}&utm_source=tiktok&utm_campaign=gta-6-%D0%BD%D0%BE%D0%B2%D0%B0-%D0%BC%D0%B0%D0%BF%D0%B0&utm_content=var_1#buy"
	if err != nil || got != want {
		t.Fatalf("%v\n got %s\nwant %s", err, got, want)
	}
	if yt := ForPlatform(got, "youtube"); !strings.Contains(yt, "utm_source=youtube&") || strings.Contains(yt, "tiktok") {
		t.Error(yt)
	}
	if plain := "https://shop.example/a"; ForPlatform(plain, "youtube") != plain {
		t.Error("untagged links must not change")
	}
	for _, bad := range []string{"", "javascript:alert(1)", "shop.example", "https://user:pass@shop.example"} {
		if out, err := OfferURL(bad, "youtube", "c", "v"); err == nil {
			t.Errorf("%q accepted as %q", bad, out)
		}
	}
}
