package db

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type dedicatedFarm struct {
	*Store
	t     *testing.T
	now   time.Time
	topic Topic
	camp  Campaign
}

func newDedicatedFarm(t *testing.T, target int) *dedicatedFarm {
	t.Helper()
	s, now := missionSetup(t)
	topic, err := s.CreateTopic(context.Background(), "brand_uk", "client topic", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.StartCampaign(context.Background(), "acct_uk", CampaignInput{ClientName: "Acme", CTAText: "Try Acme",
		Mode: CampaignModeDedicated, Brief: "Show the app", Target: &target}, now)
	if err != nil {
		t.Fatal(err)
	}
	return &dedicatedFarm{Store: s, t: t, now: now, topic: topic, camp: c}
}

func (f *dedicatedFarm) order() (Variant, error) {
	f.now = f.now.Add(time.Minute)
	return f.CreateStoryboard(context.Background(), f.topic, Storyboard{Script: "{}", Preset: "short_40s", CampaignID: f.camp.ID,
		AngleTitle: "Angle " + FormatTime(f.now), Route: GeoRoute{Preset: "short_40s", Accounts: []string{"acct_uk"}}}, f.now)
}

func (f *dedicatedFarm) open() bool {
	f.t.Helper()
	c, _, _, err := f.ActiveDedicatedCampaignForBrand(context.Background(), "brand_uk", f.now)
	if err != nil {
		f.t.Fatal(err)
	}
	return c != nil
}

// deliver takes a rendered video through the real export confirmation.
func (f *dedicatedFarm) deliver(v Variant) {
	f.t.Helper()
	ctx := context.Background()
	execSeed(f.t, f.Store, `UPDATE variants SET status='READY' WHERE id=?`, v.ID)
	p, _, err := f.CreateOrGetPublication(ctx, Publication{VariantID: v.ID, AccountID: "acct_uk", Platform: "youtube", ScheduledAt: FormatTime(f.now)}, f.now)
	if err != nil {
		f.t.Fatal(err)
	}
	execSeed(f.t, f.Store, `UPDATE publications SET status='EXPORTED' WHERE id=?`, p.ID)
	if err := f.ConfirmExport(ctx, p.ID, "https://youtu.be/"+v.ID[len(v.ID)-10:]+"_", "public", f.now); err != nil {
		f.t.Fatal(err)
	}
}

// A published video keeps variant status READY and is counted by delivered_videos. It must take one
// place in the quota, not two, and the last place must not be sold twice.
func TestDedicatedQuotaCountsEachVideoOnce(t *testing.T) {
	f := newDedicatedFarm(t, 3)
	for i := range 3 {
		if !f.open() {
			t.Fatalf("campaign closed after %d of 3 videos", i)
		}
		v, err := f.order()
		if err != nil {
			t.Fatal(err)
		}
		if i == 2 {
			// The last place is taken by a video still in production.
			if f.open() {
				t.Fatal("a fourth video would be ordered")
			}
			if _, err := f.order(); !errors.Is(err, ErrCampaignClosed) {
				t.Fatal("quota not rechecked in the transaction", err)
			}
		}
		f.deliver(v)
		var status string
		var delivered int
		if err := f.Reader().QueryRow(`SELECT v.status, c.delivered_videos FROM variants v JOIN channel_campaigns c ON c.id=v.campaign_id
 WHERE v.id=?`, v.ID).Scan(&status, &delivered); err != nil || status != "READY" || delivered != i+1 {
			t.Fatal(status, delivered, err)
		}
	}
	if f.open() {
		t.Fatal("a filled campaign stays open")
	}
	if m, err := f.ChannelMission(context.Background(), "acct_uk"); err != nil || m.Mission != MissionGrowth {
		t.Fatal(m, err)
	}
}

// Rejected videos and finally cancelled slots give their place back.
func TestDedicatedQuotaReleasesDeadVideos(t *testing.T) {
	f := newDedicatedFarm(t, 1)
	v, err := f.order()
	if err != nil || f.open() {
		t.Fatal(err)
	}
	execSeed(t, f.Store, `UPDATE variants SET status='QUARANTINE' WHERE id=?`, v.ID)
	if !f.open() {
		t.Fatal("a rejected video keeps the place")
	}
	if v, err = f.order(); err != nil {
		t.Fatal(err)
	}
	execSeed(t, f.Store, `UPDATE variants SET status='READY' WHERE id=?`, v.ID)
	p, _, err := f.CreateOrGetPublication(context.Background(), Publication{VariantID: v.ID, AccountID: "acct_uk", Platform: "youtube",
		ScheduledAt: FormatTime(f.now)}, f.now)
	if err != nil || f.open() {
		t.Fatal(err)
	}
	execSeed(t, f.Store, `UPDATE publications SET status='CANCELLED' WHERE id=?`, p.ID)
	if !f.open() {
		t.Fatal("a cancelled slot keeps the place")
	}
}

// Either the whole client video exists or none of it: a failure while binding the campaign must not
// leave an ordinary-looking video with the client's script.
func TestDedicatedStoryboardIsAtomic(t *testing.T) {
	f := newDedicatedFarm(t, 2)
	execSeed(t, f.Store, `CREATE TRIGGER crash BEFORE UPDATE OF campaign_id ON variants BEGIN SELECT RAISE(ABORT,'crash'); END`)
	if _, err := f.order(); err == nil || !strings.Contains(err.Error(), "crash") {
		t.Fatal(err)
	}
	var left int
	if err := f.Reader().QueryRow(`SELECT (SELECT count(*) FROM variants WHERE id!='var_uk')+(SELECT count(*) FROM topic_angles)+
 (SELECT count(*) FROM source_clips WHERE id!='clip_uk')`).Scan(&left); err != nil || left != 0 {
		t.Fatal("orphans after a crash", left, err)
	}
	execSeed(t, f.Store, `DROP TRIGGER crash`)
	v, err := f.order()
	if err != nil {
		t.Fatal(err)
	}
	var campaign string
	if err := f.Reader().QueryRow(`SELECT campaign_id FROM variants WHERE id=?`, v.ID).Scan(&campaign); err != nil || campaign != f.camp.ID {
		t.Fatal(campaign, err)
	}
	// A campaign the owner stopped while the model was writing is refused as well.
	if _, err := f.EndCampaign(context.Background(), "acct_uk", f.now); err != nil {
		t.Fatal(err)
	}
	if _, err := f.order(); !errors.Is(err, ErrCampaignClosed) {
		t.Fatal(err)
	}
}

// A client video is only for the channel that sold it, in that channel's language.
func TestGuardHoldsDedicatedVideoOffForeignChannels(t *testing.T) {
	f := newDedicatedFarm(t, 5)
	ctx := context.Background()
	at := FormatTime(f.now)
	mgChannel(t, f.Store, "acct_two", "@two", 3, at)
	made := map[string]Variant{}
	for _, id := range []string{"ok", "channel", "geo", "lang"} {
		v, err := f.order()
		if err != nil {
			t.Fatal(err)
		}
		made[id] = v
	}
	if to, err := f.GeoDestinations(ctx, made["ok"].ID); err != nil || len(to) != 1 || to[0] != "acct_uk" {
		t.Fatal(to, err)
	}
	execSeed(t, f.Store, `UPDATE variants SET geo_targets='["acct_two"]' WHERE id=?`, made["geo"].ID)
	execSeed(t, f.Store, `UPDATE variants SET language='de-DE' WHERE id=?`, made["lang"].ID)
	for id, tc := range map[string]struct{ account, why string }{
		"ok": {"acct_uk", ""}, "channel": {"acct_two", "іншого каналу"}, "geo": {"acct_uk", "GeoROI"}, "lang": {"acct_uk", "de-DE"},
	} {
		mgPub(t, f.Store, "pub_"+id, made[id].ID, tc.account, at)
		v, err := f.PublicationGuard(ctx, "pub_"+id, f.now, true)
		if err != nil || v.Allow != (tc.why == "") || !strings.Contains(v.Reason, tc.why) {
			t.Fatalf("%s: %+v %v", id, v, err)
		}
		if st, _, _ := mgStatus(t, f.Store, "pub_"+id); (st == "ACTION_REQUIRED") != (tc.why != "") {
			t.Fatal(id, st)
		}
	}
}
