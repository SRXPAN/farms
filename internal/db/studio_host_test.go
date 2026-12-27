package db

import (
	"context"
	"testing"
	"time"
)

func TestHostStyleRoundTripAndBrandOrder(t *testing.T) {
	s, first := openTopicStore(t)
	ctx, now := context.Background(), time.Now()
	second, err := s.CreateBrand(ctx, Brand{Slug: "two", Name: "Two", Niche: "n", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC"}, now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	for want, id := range []string{first.ID, second.ID} {
		got, order, err := s.GetHostStyle(ctx, id)
		if err != nil || got != DefaultHostStyle() || order != want {
			t.Fatalf("%s: %+v order %d %v", id, got, order, err)
		}
	}
	// Defaults of the code and of the migration must agree once a row exists.
	if err := s.SetStudioU3(ctx, first.ID, DefaultStudioU3(), now); err != nil {
		t.Fatal(err)
	}
	if got, _, err := s.GetHostStyle(ctx, first.ID); err != nil || got != DefaultHostStyle() {
		t.Fatalf("column defaults: %+v %v", got, err)
	}
	want := HostStyle{Mascot: "file:me.png", MascotHue: 200, SizePct: 30, Side: "right", PaceSec: 0, SubKeyColor: "", AutoSFX: false, ShowStyle: "host"}
	for _, id := range []string{first.ID, second.ID} { // with and without an existing row
		if err := s.SetHostStyle(ctx, id, want, now); err != nil {
			t.Fatal(err)
		}
		if got, _, err := s.GetHostStyle(ctx, id); err != nil || got != want {
			t.Fatalf("%+v %v", got, err)
		}
	}
	if err := s.SetStudioU3(ctx, first.ID, DefaultStudioU3(), now); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := s.GetHostStyle(ctx, first.ID); got != want {
		t.Fatalf("another form of the studio reset the mascot: %+v", got)
	}
	for name, change := range map[string]func(*HostStyle){
		"path": func(h *HostStyle) { h.Mascot = "file:../x.png" }, "hue": func(h *HostStyle) { h.MascotHue = 360 },
		"style": func(h *HostStyle) { h.ShowStyle = "3d" }, "size": func(h *HostStyle) { h.SizePct = 90 }, "side": func(h *HostStyle) { h.Side = "top" },
		"pace": func(h *HostStyle) { h.PaceSec = 0.2 }, "colour": func(h *HostStyle) { h.SubKeyColor = "red" },
	} {
		bad := want
		change(&bad)
		if s.SetHostStyle(ctx, first.ID, bad, now) == nil {
			t.Errorf("%s must be refused", name)
		}
	}
}
