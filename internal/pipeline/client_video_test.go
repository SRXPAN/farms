package pipeline

import (
	"context"
	"slices"
	"strings"
	"testing"

	"farms/internal/db"
	"farms/internal/monetize"
)

// Two client videos sold for a brand with two channels: both are written from the brief, tied to the
// client's channel only, and the next generation is an ordinary video again.
func TestClientVideosStopAtTheSoldNumber(t *testing.T) {
	ctx := context.Background()
	f := newMoneyFarm(t, geoStoryReply)
	if _, err := f.Store.CreateAccount(ctx, db.PlatformAccount{ID: "acc_yt", BrandID: f.topic.BrandID,
		Platform: "youtube", Handle: "@en_yt", MaxPostsPerDay: 10}, regressNow); err != nil {
		t.Fatal(err)
	}
	if err := f.Store.SetTopicPolicy(ctx, f.topic.ID, monetize.Policy{CTA: monetize.CTAOff}); err != nil {
		t.Fatal(err)
	}
	two := 2
	camp, err := f.Store.StartCampaign(ctx, "acc_yt", db.CampaignInput{ClientName: "Acme", OfferURL: "https://acme.example/app",
		Mode: db.CampaignModeDedicated, Brief: "Show the Acme app", Target: &two}, regressNow)
	if err != nil {
		t.Fatal(err)
	}
	gen, err := f.generateTopicVideos(ctx, f.topic.ID, 3)
	if err != nil || len(gen.Created) != 3 {
		t.Fatal(gen, err)
	}
	for i, id := range gen.Created {
		var campaign string
		if err := f.Store.Reader().QueryRow(`SELECT coalesce(campaign_id,'') FROM variants WHERE id=?`, id).Scan(&campaign); err != nil {
			t.Fatal(err)
		}
		client := i < 2
		if (campaign == camp.ID) != client || strings.Contains(f.prompts[i], "Show the Acme app") != client {
			t.Fatalf("video %d: campaign %q", i, campaign)
		}
		if to, err := f.Store.GeoDestinations(ctx, id); err != nil || client && !slices.Equal(to, []string{"acc_yt"}) {
			t.Fatal(i, to, err)
		}
	}
}

// With the click tracker on, a client video is tracked through the client's own link. It was compared
// with the brand's offer before, so it never got a slot.
func TestClientVideoIsScheduledWithTheClientLink(t *testing.T) {
	ctx, target := context.Background(), 1
	f := newMoneyFarm(t, geoStoryReply)
	f.measured = "64.6"
	if err := f.Store.SetTopicPolicy(ctx, f.topic.ID, monetize.Policy{CTA: monetize.CTAOff}); err != nil {
		t.Fatal(err)
	}
	f.Config.Extras = map[string]string{"TRACKER_ORIGIN": "https://go.example.com",
		"TRACKER_SIGNING_SECRET": strings.Repeat("s", 48), "TRACKER_PULL_TOKEN": strings.Repeat("p", 48)}
	if _, err := f.Store.StartCampaign(ctx, "acc_en", db.CampaignInput{ClientName: "Acme", OfferURL: "https://acme.example/app",
		Mode: db.CampaignModeDedicated, Brief: "Show the Acme app", Target: &target}, regressNow); err != nil {
		t.Fatal(err)
	}
	gen, sum, err := f.generateAndRender(ctx, "boot", f.topic.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	var link string
	if err := f.Store.Reader().QueryRow(`SELECT coalesce(tracking_url,'') FROM publications`).Scan(&link); err != nil {
		v, _ := f.Store.GetVariantView(ctx, gen.Created[0])
		t.Fatalf("the client video has no slot: %v %v, %s %s", err, sum.Warnings, v.Status, v.QCReport)
	}
	if !strings.HasPrefix(link, "https://go.example.com/") {
		t.Fatal("no tracked link", link)
	}
}
