package pipeline

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"farms/internal/db"
	"farms/internal/monetize"
)

func geoStoryReply(prompt string, call int) string {
	n := 6
	if strings.Contains(prompt, "175-215 words") {
		n = 13
	}
	return storyReply(fmt.Sprintf("Angle %d", call), plainCaption, n)
}

func TestUSLongTikTokWithoutTopicOverride(t *testing.T) {
	ctx := context.Background()
	f := newMoneyFarm(t, geoStoryReply)
	f.measured = "64.6"
	gen, sum, err := f.generateAndRender(ctx, "boot", f.topic.ID, 1)
	if err != nil || len(gen.Created) != 1 || sum.VariantsRendered != 1 || sum.PublicationsExported != 1 {
		t.Fatal(gen, sum, err)
	}
	v, err := f.Store.GetVariantView(ctx, gen.Created[0])
	if err != nil || v.DurationPreset != monetize.Rewards70 || v.QCStatus != db.QCPassed || v.PubStatus != "EXPORTED" {
		t.Fatal(v, err)
	}
	if len(f.prompts) != 1 || !strings.Contains(f.prompts[0], "12-16 scenes") {
		t.Fatal(f.prompts)
	}
}

func TestGeoStoryboardReselectsFormatPerVideo(t *testing.T) {
	ctx := context.Background()
	f := newMoneyFarm(t, geoStoryReply)
	_, err := f.Store.CreateAccount(ctx, db.PlatformAccount{ID: "acc_yt", BrandID: f.topic.BrandID,
		Platform: "youtube", Handle: "@en_yt", MaxPostsPerDay: 10}, regressNow)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Store.SetTopicPolicy(ctx, f.topic.ID, monetize.Policy{CTA: monetize.CTAAlways}); err != nil {
		t.Fatal(err)
	}
	gen, err := f.generateTopicVideos(ctx, f.topic.ID, 2)
	if err != nil || len(gen.Created) != 2 || len(f.prompts) != 2 {
		t.Fatal(gen, err)
	}
	for i, want := range []struct{ account, platform, preset, words string }{
		{"acc_yt", "youtube", monetize.Short40, "95-125 words"},
		{"acc_en", "tiktok", monetize.Rewards70, "175-215 words"},
	} {
		v, err := f.Store.GetVariantView(ctx, gen.Created[i])
		if err != nil || v.DurationPreset != want.preset || !strings.Contains(v.OfferURL, "utm_source="+want.platform) ||
			!strings.Contains(f.prompts[i], want.words) {
			t.Fatalf("video %d: %+v %v", i, v, err)
		}
		accounts, err := f.Store.GeoDestinations(ctx, v.ID)
		if err != nil || !slices.Equal(accounts, []string{want.account}) {
			t.Fatalf("video %d: %v %v", i, accounts, err)
		}
	}
}

func TestGeoPausedGenerationKeepsLegacyHeldDraft(t *testing.T) {
	ctx := context.Background()
	f := newMoneyFarm(t, geoStoryReply)
	_, err := f.Store.EditRegion(ctx, "US", regressNow, func(r *db.RegionPolicy) error {
		r.Enabled = false
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.generateTopicVideos(ctx, f.topic.ID, 1); !errors.Is(err, db.ErrGeoPaused) || len(f.prompts) != 0 {
		t.Fatalf("paused route: %v prompts=%d", err, len(f.prompts))
	}
	draft, err := f.orderStories(ctx, f.topic.ID, 1, StoryOrder{Hold: true})
	if err != nil || len(draft.Created) != 1 {
		t.Fatal(draft, err)
	}
	var held, legacy bool
	var preset string
	err = f.Store.Reader().QueryRowContext(ctx,
		"SELECT storyboard_hold,geo_targets IS NULL,duration_preset FROM variants WHERE id=?", draft.Created[0]).Scan(&held, &legacy, &preset)
	if err != nil || !held || !legacy || preset != monetize.Short40 {
		t.Fatal(held, legacy, preset, err)
	}
}
