package db

import (
	"context"
	"strings"
	"testing"
	"time"

	"farms/internal/rights"
)

// footageFarm has the same two sources in the topics of two brands and one video of the first brand.
func footageFarm(t *testing.T, script string) (*Store, map[string]string) {
	t.Helper()
	ctx, now := context.Background(), time.Now()
	s, a := openTopicStore(t)
	b, err := s.CreateBrand(ctx, Brand{Slug: "c", Name: "C", Niche: "news", Language: "uk-UA", MarketCountry: "UA", TargetTimezone: "UTC"}, now)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{"a": a.ID, "b": b.ID}
	for _, name := range []string{"a", "b"} {
		brand := ids[name]
		topic, err := s.CreateTopic(ctx, brand, "Old bridge "+name, nil, now)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.SetAutoTopic(ctx, topic.ID, false, 1, 1, true); err != nil { // both share their footage
			t.Fatal(err)
		}
		shots, err := s.InsertTopicShots(ctx, topic.ID, []TopicShot{
			{FilePath: name + "1.mp4", DurationMs: 3000, SourceURL: "https://youtu.be/tour1234567", SourceTitle: "Tour"},
			{FilePath: name + "2.mp4", DurationMs: 3000, SourceURL: "https://youtu.be/tour1234567", SourceTitle: "Tour"},
			{FilePath: name + "3.mp4", DurationMs: 3000, SourceURL: "https://commons.wikimedia.org/wiki/File:Bridge.webm", SourceTitle: "Bridge", Author: "Ann", License: "CC BY 4.0"},
			{FilePath: name + "4.mp4", DurationMs: 3000, SourceURL: "local://upload", SourceTitle: "Mine"},
		}, now)
		if err != nil || len(shots) != 4 {
			t.Fatal(len(shots), err)
		}
		var verdicts []ShotVerdict
		for i, sh := range shots {
			ids[name+string(rune('1'+i))] = sh.ID
			verdicts = append(verdicts, ShotVerdict{ShotID: sh.ID, IsClean: true, Tags: []string{"bridge"}})
		}
		if err := s.ApplyShotVerdicts(ctx, verdicts); err != nil {
			t.Fatal(err)
		}
		if name == "a" {
			script = strings.NewReplacer("$a1", ids["a1"], "$a3", ids["a3"]).Replace(script)
			v, err := s.CreateStoryboard(ctx, topic, Storyboard{VoiceID: "v", Script: script, AngleTitle: "Bridge", HookSummary: "h", Preset: "short_40s", ShotIDs: []string{ids["a1"], ids["a3"]}}, now)
			if err != nil {
				t.Fatal(err)
			}
			ids["video"] = v.ID
		}
	}
	return s, ids
}

const (
	oldScript  = `{"shot_ids":["$a1","$a3"],"scenes":[{},{}]}`
	castScript = `{"shot_ids":["$a1","$a3"],"scenes":[{"pick":{"shot":"$a1","state":"ok"}},{"pick":{"shot":"$a3","state":"ok"}}]}`
)

func inPool(t *testing.T, s *Store, id string) (ok bool) {
	t.Helper()
	if err := s.Reader().QueryRow("SELECT EXISTS(SELECT 1 FROM editorial_pool WHERE id=?)", id).Scan(&ok); err != nil {
		t.Fatal(err)
	}
	return ok
}

func TestOneDecisionCoversASourceOfOneBrand(t *testing.T) {
	ctx, now := context.Background(), time.Now()
	s, ids := footageFarm(t, castScript)
	if err := s.CheckFootage(ctx, ids["video"], "youtube"); err == nil || !strings.Contains(err.Error(), "Tour") {
		t.Fatal("unknown rights went through", err)
	}
	proof := "Лист від автора https://user:pass@mail.example/letter?id=4&X-Amz-Signature=SECRET"
	if err := s.SetFootageGrant(ctx, ids["a2"], &rights.Grant{Kind: rights.Contract, Proof: proof, Platforms: []string{"youtube"}}, now); err != nil {
		t.Fatal(err)
	}
	if err := s.CheckFootage(ctx, ids["video"], "youtube"); err != nil {
		t.Fatal("the decision about one shot covers the whole source", err)
	}
	if err := s.CheckFootage(ctx, ids["video"], "youtube", "tiktok"); err == nil {
		t.Fatal("the permission does not reach TikTok")
	}
	mine, err := s.FootageGrants(ctx, ids["a"])
	if err != nil || len(mine) != 1 {
		t.Fatal(mine, err)
	}
	for _, g := range mine {
		if strings.Contains(g.Proof, "SECRET") || strings.Contains(g.Proof, "pass@") || !strings.Contains(g.Proof, "Лист від автора") {
			t.Fatal(g.Proof)
		}
	}
	if other, err := s.FootageGrants(ctx, ids["b"]); err != nil || len(other) != 0 {
		t.Fatal("another brand got the permission", other, err)
	}

	if err := s.SetFootageGrant(ctx, ids["a1"], &rights.Grant{Kind: rights.Denied}, now); err != nil {
		t.Fatal(err)
	}
	if inPool(t, s, ids["a1"]) || inPool(t, s, ids["a2"]) || !inPool(t, s, ids["a3"]) || !inPool(t, s, ids["b1"]) {
		t.Fatal("a withdrawal closes the source of one brand and nothing else")
	}
	if err := s.SetFootageGrant(ctx, ids["a4"], &rights.Grant{Kind: rights.Denied}, now); err != nil {
		t.Fatal(err)
	}
	if inPool(t, s, ids["a4"]) || !inPool(t, s, ids["b4"]) {
		t.Fatal("an uploaded file is its own source")
	}
	if err := s.SetFootageGrant(ctx, ids["a1"], nil, now); err != nil || !inPool(t, s, ids["a1"]) {
		t.Fatal("the terms of the page are back", err)
	}
}

// A video of the old route keeps working with unknown rights. A plain withdrawal stops it too.
func TestOldVideosStopOnlyOnAWithdrawal(t *testing.T) {
	ctx, now := context.Background(), time.Now()
	s, ids := footageFarm(t, oldScript)
	if err := s.CheckFootage(ctx, ids["video"], "youtube"); err != nil {
		t.Fatal(err)
	}
	if credits, err := s.FootageCredits(ctx, ids["video"]); err != nil || credits != nil {
		t.Fatal("the caption of an old video changed", credits, err)
	}
	if err := s.SetFootageGrant(ctx, ids["a1"], &rights.Grant{Kind: rights.Denied}, now); err != nil {
		t.Fatal(err)
	}
	if err := s.CheckFootage(ctx, ids["video"], "youtube"); err == nil {
		t.Fatal("a withdrawn permission still publishes")
	}
	if err := s.CheckFootage(ctx, "nobody"); err != nil {
		t.Fatal(err)
	}
}

func TestCreditsNameEverySourceOnce(t *testing.T) {
	ctx, now := context.Background(), time.Now()
	s, ids := footageFarm(t, castScript)
	if err := s.SetFootageGrant(ctx, ids["a1"], &rights.Grant{Kind: rights.Press, Proof: "press kit", Attribution: true}, now); err != nil {
		t.Fatal(err)
	}
	manifest := `{"cuts":[{"shot_id":"` + ids["a1"] + `"},{"shot_id":"` + ids["a2"] + `"},{"shot_id":"` + ids["a3"] + `"},{"shot_id":"gone"}]}`
	if _, err := s.Writer().Exec("UPDATE variants SET render_manifest=? WHERE id=?", manifest, ids["video"]); err != nil {
		t.Fatal(err)
	}
	credits, err := s.FootageCredits(ctx, ids["video"])
	if err != nil || strings.Join(credits, "; ") != "Tour; Ann, Bridge, CC BY" {
		t.Fatal(credits, err)
	}
}

// A lack of footage gives the video back to its author, and only a running render may do that.
func TestParkedVideoWaitsForItsAuthor(t *testing.T) {
	ctx, now := context.Background(), time.Now()
	s, ids := footageFarm(t, castScript)
	id := ids["video"]
	if err := s.ParkVideo(ctx, id, castScript, "бракує", now); err == nil {
		t.Fatal("a video that is not rendering was parked")
	}
	if _, err := s.Writer().Exec("UPDATE variants SET status='RENDERING',locked_at=?,worker_boot_id='boot' WHERE id=?", FormatTime(now), id); err != nil {
		t.Fatal(err)
	}
	v, err := s.GetVariantView(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	next := strings.Replace(v.ScriptJSON, `"state":"ok"`, `"state":"short"`, 1)
	if err := s.SaveScenePicks(ctx, id, "stale", next); err == nil {
		t.Fatal("a stale script was replaced")
	}
	if err := s.SaveScenePicks(ctx, id, v.ScriptJSON, next); err != nil {
		t.Fatal(err)
	}
	parked := strings.Replace(next, `"shot_ids":["`+ids["a1"]+`","`+ids["a3"]+`"]`, `"shot_ids":[]`, 1)
	if err := s.ParkVideo(ctx, id, parked, "бракує 4 с", now); err != nil {
		t.Fatal(err)
	}
	var status, reason string
	var hold, slots int
	if err := s.Reader().QueryRow(`SELECT status,storyboard_hold,error_reason,(SELECT count(*) FROM shot_slots WHERE variant_id=v.id AND rendered=0)
 FROM variants v WHERE id=?`, id).Scan(&status, &hold, &reason, &slots); err != nil {
		t.Fatal(err)
	}
	if status != "MUTATED" || hold != 1 || reason != "бракує 4 с" || slots != 0 {
		t.Fatal(status, hold, reason, slots)
	}
}
