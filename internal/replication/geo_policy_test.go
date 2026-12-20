package replication

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"farms/internal/db"
	"farms/internal/monetize"
)

func (f *geoFarm) noWork(t *testing.T) {
	t.Helper()
	before := f.calls.Load()
	if got, err := f.RunAuto(f.ctx, 5); err != nil || len(got) > 0 || f.calls.Load() != before {
		t.Fatal(got, err, f.calls.Load())
	}
}

func (f *geoFarm) setEnabled(t *testing.T, region string, enabled bool) {
	t.Helper()
	_, err := f.Store.EditRegion(f.ctx, region, f.now(), func(p *db.RegionPolicy) error {
		p.Enabled = enabled
		return nil
	})
	mustOK(t, err)
}

func TestGeoManualRulePrecedenceAndPauses(t *testing.T) {
	f := newGeoFarm(t, func(prompt string, attempt int32) string {
		if !strings.Contains(prompt, "95-125 words") {
			t.Error("explicit rule should select matching YouTube account")
		}
		return localizedReply("de-DE", 6, attempt)
	})
	src, dst := f.account(t, "US", "youtube"), f.account(t, "DE", "youtube")
	tt, err := f.Store.CreateAccount(f.ctx, db.PlatformAccount{BrandID: dst.BrandID, Platform: "tiktok", Handle: "@de_tt"}, f.now())
	mustOK(t, err)
	f.allocate(t, map[string]int{tt.ID: 1})
	best := f.hit(t, src, "Best", 7000)
	small := f.hit(t, src, "Small", 4600)
	rule := db.ReplicationRule{SourceBrandID: src.BrandID, TargetBrandID: dst.BrandID, MinViews24h: 4500, MinViews48h: 10000}
	save := func() {
		_, err := f.Store.SaveReplicationRule(f.ctx, rule, f.now())
		mustOK(t, err)
	}
	save()
	f.noWork(t) // A disabled pair still belongs to the operator.
	rule.Enabled, rule.MinViews24h = true, 8000
	save()
	f.noWork(t) // The automatic 5000 threshold cannot override the stricter manual one.
	rule.MinViews24h = 4500
	save()
	for _, code := range []string{"US", "DE"} {
		f.setEnabled(t, code, false)
		f.noWork(t)
		if _, err := f.ClonePublication(f.ctx, best.ID, dst.BrandID); !errors.Is(err, db.ErrGeoPaused) {
			t.Fatalf("paused %s: %v", code, err)
		}
		f.setEnabled(t, code, true)
	}
	mustOK(t, f.Store.SetAllocatorMode(f.ctx, "manual", f.now()))
	for _, pub := range []db.Publication{best, small} {
		got, err := f.RunAuto(f.ctx, 1)
		if err != nil || len(got) != 1 || got[0].SourcePubID != pub.ID {
			t.Fatal(got, err)
		}
		view, err := f.Store.GetVariantView(f.ctx, got[0].TargetVariantID)
		if err != nil || view.DurationPreset != monetize.Short40 || !strings.Contains(view.OfferURL, "utm_source=youtube") {
			t.Fatal(view, err)
		}
		ids, err := f.Store.GeoDestinations(f.ctx, view.ID)
		if err != nil || !slices.Equal(ids, []string{dst.ID}) {
			t.Fatal(ids, err)
		}
	}
	mustOK(t, f.Store.SetAllocatorMode(f.ctx, "auto", f.now()))
	lanes, err := f.Store.CloneLanes(f.ctx, f.now())
	if err != nil || len(lanes) != 1 || lanes[0].Remaining != 1 || f.calls.Load() != 2 {
		t.Fatal(lanes, err, f.calls.Load())
	}
	f.noWork(t)
}

func TestGeoAutomaticLimitsAndNoReverseClone(t *testing.T) {
	f := newGeoFarm(t, func(prompt string, attempt int32) string {
		n := 6
		if strings.Contains(prompt, "175-215 words") {
			n = 12
		}
		return localizedReply("fr-FR", n, attempt)
	})
	src, dst := f.account(t, "UK", "youtube"), f.account(t, "FR", "youtube")
	tt, err := f.Store.CreateAccount(f.ctx, db.PlatformAccount{BrandID: dst.BrandID, Platform: "tiktok", Handle: "@fr_tt"}, f.now())
	mustOK(t, err)
	top := f.hit(t, src, "Top hit", 9000)
	second := f.hit(t, src, "Second hit", 5100)
	f.hit(t, src, "Below threshold", 4999)
	f.noWork(t) // No allocation today.
	f.allocate(t, map[string]int{src.ID: 1, dst.ID: 1, tt.ID: 1})
	f.AllocatorMode = "manual" // env on restart before the first stored override
	f.noWork(t)
	f.AllocatorMode = "auto"
	mustOK(t, f.Store.SetAllocatorMode(f.ctx, "manual", f.now()))
	f.noWork(t)
	mustOK(t, f.Store.SetAllocatorMode(f.ctx, "auto", f.now()))
	f.AllocatorMode = "manual" // subsequent explicit UI choice takes precedence
	for _, region := range []string{"UK", "FR"} {
		f.setEnabled(t, region, false)
		f.noWork(t)
		f.setEnabled(t, region, true)
	}
	first, err := f.RunAuto(f.ctx, 1)
	if err != nil || len(first) != 1 || first[0].SourcePubID != top.ID {
		t.Fatal(first, err)
	}
	next, err := f.RunAuto(f.ctx, 10)
	if err != nil || len(next) != 1 || next[0].SourcePubID != second.ID || f.calls.Load() != 2 {
		t.Fatal(next, err, f.calls.Load())
	}
	targets := make(map[string]string)
	for _, res := range []CloneResult{first[0], next[0]} {
		ids, err := f.Store.GeoDestinations(f.ctx, res.TargetVariantID)
		if err != nil || len(ids) != 1 {
			t.Fatal(ids, err)
		}
		targets[ids[0]] = res.TargetVariantID
	}
	if targets[tt.ID] == "" || targets[dst.ID] == "" {
		t.Fatal(targets)
	}
	// A translated hit may not start a chain of clones in either direction.
	published := f.now().Add(-36 * time.Hour)
	back, _, err := f.Store.CreateOrGetPublication(f.ctx, db.Publication{VariantID: targets[dst.ID], AccountID: dst.ID,
		Platform: dst.Platform, ScheduledAt: db.FormatTime(published)}, published)
	mustOK(t, err)
	_, err = f.Store.Writer().Exec("UPDATE publications SET status='PUBLISHED',studio_visibility='public',published_at=? WHERE id=?",
		db.FormatTime(published), back.ID)
	mustOK(t, err)
	views := int64(40000)
	mustOK(t, f.Store.SaveMetric(f.ctx, back.ID, db.Metric{Views: &views}, nil, published.Add(30*time.Hour)))
	f.allocate(t, map[string]int{src.ID: 1, dst.ID: 2, tt.ID: 2})
	f.noWork(t) // Free slots on every account, only the reverse translation and a low-view video are left.
	_, err = f.Store.SaveReplicationRule(f.ctx, db.ReplicationRule{SourceBrandID: dst.BrandID, TargetBrandID: src.BrandID,
		MinViews24h: 5000, MinViews48h: 10000, Enabled: true}, f.now())
	mustOK(t, err)
	f.noWork(t)
}

func TestGeoLocaleAndLengthCorrection(t *testing.T) {
	f := newGeoFarm(t, func(prompt string, attempt int32) string {
		reply := localizedReply("de-DE", 12, attempt)
		if attempt == 1 {
			var short storyboard
			mustOK(t, json.Unmarshal([]byte(reply), &short))
			for i := range short.Scenes {
				short.Scenes[i].Narration = "Das ist der Weg."
			}
			data, _ := json.Marshal(short)
			return string(data)
		}
		if !strings.Contains(prompt, "Previous output rejected") || !strings.Contains(prompt, "175..215") {
			t.Error("correction must identify the target word budget")
		}
		return reply
	})
	src, dst := f.account(t, "US", "youtube"), f.account(t, "DE", "tiktok")
	f.hit(t, src, "Original", 5400)
	for _, region := range []string{"FR", "DE"} {
		_, err := f.Store.EditChannelAllocation(f.ctx, dst.ID, f.now(), func(ch *db.ChannelAllocation) error {
			ch.RegionCode = region
			return nil
		})
		mustOK(t, err)
		f.allocate(t, map[string]int{dst.ID: 1})
		if region == "FR" {
			f.noWork(t) // French region, German brand.
		}
	}
	if got, err := f.RunAuto(f.ctx, 1); err != nil || len(got) != 1 || f.calls.Load() != 2 {
		t.Fatal(got, err, f.calls.Load())
	}
}

func TestGeoPolicyChangedDuringTranslation(t *testing.T) {
	for _, manualRule := range []bool{false, true} {
		var f *geoFarm
		f = newGeoFarm(t, func(prompt string, attempt int32) string {
			if attempt == 1 {
				f.setEnabled(t, "US", false)
			}
			return localizedReply("de-DE", 6, attempt)
		})
		src, dst := f.account(t, "US", "youtube"), f.account(t, "DE", "youtube")
		pub := f.hit(t, src, "Original", 5400)
		f.allocate(t, map[string]int{dst.ID: 1})
		if manualRule {
			_, err := f.Store.SaveReplicationRule(f.ctx, db.ReplicationRule{SourceBrandID: src.BrandID, TargetBrandID: dst.BrandID,
				MinViews24h: 5000, MinViews48h: 10000, Enabled: true}, f.now())
			mustOK(t, err)
		}
		got, err := f.RunAuto(f.ctx, 1)
		if len(got) != 0 || f.calls.Load() != 1 || manualRule && err != nil {
			t.Fatal(got, err, f.calls.Load())
		}
		var n int
		mustOK(t, f.Store.Reader().QueryRowContext(f.ctx, "SELECT count(*) FROM variants WHERE brand_id=?", dst.BrandID).Scan(&n))
		if n != 0 {
			t.Fatalf("created %d variants while paused", n)
		}
		f.setEnabled(t, "US", true)
		got, err = f.RunAuto(f.ctx, 1)
		if err != nil || len(got) != 1 || got[0].SourcePubID != pub.ID {
			t.Fatal(got, err)
		}
		f.noWork(t)
	}
}

func TestGeoCompetingCloneWinsDuringTranslation(t *testing.T) {
	var f *geoFarm
	var pub db.Publication
	var src, dst db.PlatformAccount
	var winner string
	f = newGeoFarm(t, func(prompt string, attempt int32) string {
		topic, found, err := f.findBrandTopic(f.ctx, dst.BrandID, "Original")
		if !found || err != nil {
			t.Fatal(topic, err)
		}
		reply := localizedReply("de-DE", 6, attempt)
		v, err := f.Store.CreateStoryboard(f.ctx, topic, db.Storyboard{Script: reply, Preset: monetize.Short40}, f.now())
		mustOK(t, err)
		winner = v.ID
		_, err = f.Store.RecordReplication(f.ctx, db.VariantReplication{SourcePublicationID: pub.ID, SourceVariantID: pub.VariantID,
			TargetBrandID: dst.BrandID, TargetVariantID: v.ID, TargetLanguage: "de-DE", Status: "CREATED"}, f.now())
		mustOK(t, err)
		return reply
	})
	src, dst = f.account(t, "US", "youtube"), f.account(t, "DE", "youtube")
	pub = f.hit(t, src, "Original", 5400)
	res, err := f.ClonePublication(f.ctx, pub.ID, dst.BrandID)
	if err != nil || !res.Reused || res.TargetVariantID != winner || winner == "" {
		t.Fatal(res, err)
	}
	var n int
	mustOK(t, f.Store.Reader().QueryRowContext(f.ctx, "SELECT count(*) FROM variants WHERE brand_id=?", dst.BrandID).Scan(&n))
	if n != 1 {
		t.Fatalf("created %d variants for the same pair", n)
	}
	rep, err := f.Store.GetReplicationBySourceAndTarget(f.ctx, pub.ID, dst.BrandID)
	if err != nil || rep.Status != "CREATED" || rep.TargetVariantID != winner {
		t.Fatal(rep, err)
	}
}
