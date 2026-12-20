package replication

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"farms/internal/db"
	"farms/internal/monetize"
	"farms/internal/regions"
)

type geoFarm struct {
	*Service
	ctx   context.Context
	calls *atomic.Int32
}

func newGeoFarm(t *testing.T, reply func(string, int32) string) *geoFarm {
	t.Helper()
	root, store, gate, now := setupTestEnv(t)
	client, calls := mockLLMClient(t, reply)
	return &geoFarm{&Service{Root: root, Store: store, LLM: client, Sanity: gate, Now: func() time.Time { return now }},
		context.Background(), calls}
}

func (f *geoFarm) account(t *testing.T, code, platform string) db.PlatformAccount {
	t.Helper()
	r, ok := regions.Lookup(code)
	if !ok {
		t.Fatal(code)
	}
	b, err := f.Store.CreateBrand(f.ctx, db.Brand{Slug: strings.ToLower(code), Name: code, Niche: "tech",
		Language: r.Locale, MarketCountry: code, OfferURL: "https://example.com/learn"}, f.now())
	mustOK(t, err)
	mustOK(t, f.Store.SetBrandPolicy(f.ctx, b.ID, monetize.Policy{Preset: monetize.Short40, CTA: monetize.CTAAlways,
		Approve: monetize.ApproveQC}, f.now()))
	a, err := f.Store.CreateAccount(f.ctx, db.PlatformAccount{BrandID: b.ID, Platform: platform, Handle: "@" + code}, f.now())
	mustOK(t, err)
	return a
}

func (f *geoFarm) hit(t *testing.T, a db.PlatformAccount, title string, views int64) db.Publication {
	t.Helper()
	_, _, pub := seedSourceHit(t, f.ctx, f.Store, f.Root, a.BrandID, a.ID, title, title, views, f.now().Add(-36*time.Hour))
	return pub
}

func (f *geoFarm) allocate(t *testing.T, slots map[string]int) {
	t.Helper()
	_, err := f.Store.PlanAllocation(f.ctx, f.now(), "auto", db.AllocationApply, func(plan *db.AllocationPlan) {
		for _, ch := range plan.Channels {
			plan.Decisions = append(plan.Decisions, db.AllocationDecision{AccountID: ch.AccountID, RegionCode: ch.RegionCode,
				Platform: ch.Platform, OldLimit: ch.DailyLimit, NewLimit: ch.DailyLimit, RecommendedLimit: ch.DailyLimit,
				OldFormatSec: ch.FormatSec, FormatSec: ch.FormatSec, RecommendedFormatSec: ch.FormatSec,
				ReplicationSlots: slots[ch.AccountID], Reason: "test"})
		}
	})
	mustOK(t, err)
}

func localizedReply(locale string, scenes int, attempt int32) string {
	text := "This is the best way to show how the team works together in a fast city."
	if locale == "de-DE" {
		text = "Das ist der beste Weg für die neue Gruppe und das Team in der großen Stadt."
	}
	if locale == "fr-FR" {
		text = "C'est la meilleure façon de voir comment les équipes de la ville travaillent ensemble dans le quartier."
	}
	out := storyboard{AngleTitle: fmt.Sprintf("Angle %d", attempt), HookSummary: text, HookText: text, CaptionText: text}
	for i := range scenes {
		out.Scenes = append(out.Scenes, storyScene{Narration: text, Shot: i + 1, Mood: "calm"})
	}
	data, _ := json.Marshal(out)
	return string(data)
}

func TestGeoAutomaticCrossMarketFormats(t *testing.T) {
	for _, tc := range []struct{ from, to, platform string }{
		{"US", "DE", "tiktok"}, {"UK", "FR", "tiktok"}, {"DE", "US", "youtube"}, {"FR", "UK", "youtube"},
	} {
		t.Run(tc.from+"_"+tc.to, func(t *testing.T) {
			region, _ := regions.Lookup(tc.to)
			preset := monetize.PresetFor(monetize.Short40)
			if tc.platform == "tiktok" {
				preset = monetize.PresetFor(monetize.Rewards70)
			}
			f := newGeoFarm(t, func(prompt string, attempt int32) string {
				for _, want := range []string{fmt.Sprintf("into %q", region.Locale),
					fmt.Sprintf("%d-%d words", preset.MinWords, preset.MaxWords),
					fmt.Sprintf("%d-%d scenes", preset.MinScenes, preset.MaxScenes)} {
					if !strings.Contains(prompt, want) {
						t.Errorf("missing %q in prompt", want)
					}
				}
				return localizedReply(region.Locale, preset.MinScenes, attempt)
			})
			src, dst := f.account(t, tc.from, "youtube"), f.account(t, tc.to, tc.platform)
			pub := f.hit(t, src, "Original", 7000)
			if tc.platform == "youtube" {
				// A 12-scene source must be condensed into a short script.
				v, err := f.Store.GetVariantView(f.ctx, pub.VariantID)
				mustOK(t, err)
				var sb storyboard
				mustOK(t, json.Unmarshal([]byte(v.ScriptJSON), &sb))
				sb.Scenes = append(sb.Scenes, sb.Scenes...)
				sb.ShotIDs = append(sb.ShotIDs, sb.ShotIDs...)
				raw, err := json.Marshal(sb)
				mustOK(t, err)
				_, err = f.Store.Writer().Exec("UPDATE variants SET script_json=?,duration_preset=? WHERE id=?", string(raw), monetize.Rewards70, v.ID)
				mustOK(t, err)
			}
			f.allocate(t, map[string]int{dst.ID: 2})
			results, err := f.RunAuto(f.ctx, 5)
			if err != nil || len(results) != 1 || results[0].SourcePubID != pub.ID {
				t.Fatal(results, err)
			}
			res := results[0]
			view, err := f.Store.GetVariantView(f.ctx, res.TargetVariantID)
			if err != nil || view.Language != region.Locale || view.DurationPreset != preset.ID ||
				!strings.Contains(view.OfferURL, "utm_source="+tc.platform) {
				t.Fatal(view, err)
			}
			var sb storyboard
			mustOK(t, json.Unmarshal([]byte(view.ScriptJSON), &sb))
			if len(sb.Scenes) != preset.MinScenes || len(sb.ShotIDs) != len(sb.Scenes) || sb.TopicID != res.TargetTopicID {
				t.Fatal(sb)
			}
			for i, id := range sb.ShotIDs {
				shot, err := f.Store.GetTopicShot(f.ctx, id)
				if err != nil || shot.TopicID != sb.TopicID || shot.IsClean == nil || !*shot.IsClean || i > 0 && id == sb.ShotIDs[i-1] {
					t.Fatal(shot, err)
				}
			}
			targets, err := f.Store.GeoDestinations(f.ctx, view.ID)
			if err != nil || !slices.Equal(targets, []string{dst.ID}) {
				t.Fatal(targets, err)
			}
			topic, err := f.Store.GetTopic(f.ctx, sb.TopicID)
			if err != nil || topic.AutopilotEnabled {
				t.Fatal(topic, err)
			}
			if pending, err := f.Store.HasGeoClones(f.ctx); err != nil || !pending {
				t.Fatal(pending, err)
			}
			lanes, err := f.Store.CloneLanes(f.ctx, f.now())
			if err != nil || len(lanes) != 1 || lanes[0].Remaining != 1 {
				t.Fatal(lanes, err)
			}
			if again, err := f.RunAuto(f.ctx, 5); err != nil || len(again) != 0 || f.calls.Load() != 1 {
				t.Fatal(again, err, f.calls.Load())
			}
		})
	}
}
