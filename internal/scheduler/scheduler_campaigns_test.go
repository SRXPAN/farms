package scheduler

import (
	"context"
	"testing"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/pipeline"
)

// The autonomous loop ends a campaign at its deadline and hands the channel back to its base
// mission; a dry run changes nothing.
func TestCycleExpiresCampaignDeadline(t *testing.T) {
	ctx := context.Background()
	_, store := openTestStore(t, false)
	now := time.Now().UTC()
	b, err := store.CreateBrand(ctx, db.Brand{
		Slug: "camp", Name: "Camp", Niche: "tech", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC",
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	a, err := store.CreateAccount(ctx, db.PlatformAccount{BrandID: b.ID, Platform: "youtube", Handle: "@camp", AccountStatus: "ACTIVE"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.StartCampaign(ctx, a.ID, db.CampaignInput{ClientName: "Acme", CTAText: "Try Acme",
		EndsAt: now.Add(time.Hour).Format(time.RFC3339)}, now); err != nil {
		t.Fatal(err)
	}
	loop := New(pipeline.PassOptions{Store: store, DryRun: true}, config.Growth{}, nil)
	mission := func() db.ChannelMission {
		t.Helper()
		m, err := store.ChannelMission(ctx, a.ID)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	if err := loop.runCampaigns(ctx, now.Add(2*time.Hour)); err != nil || mission().Overlay != "campaign" {
		t.Fatal("dry run must not end the campaign", err, mission())
	}
	loop.Options.DryRun = false
	if err := loop.runCampaigns(ctx, now.Add(30*time.Minute)); err != nil || mission().Mission != db.MissionClientOrder {
		t.Fatal("the campaign runs until its deadline", err, mission())
	}
	if err := loop.runCampaigns(ctx, now.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if m := mission(); m.Mission != db.MissionGrowth || m.Priority != 3 || m.Overlay != "" {
		t.Fatal("the channel returns to its base mission", m)
	}
	if cur, err := store.ActiveCampaign(ctx, a.ID); err != nil || cur != nil {
		t.Fatal(cur, err)
	}
}
