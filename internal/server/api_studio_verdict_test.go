package server

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/db"
	"farms/internal/monetize"
	"farms/internal/pipeline"
	"farms/internal/verdict"
)

// The studio of the check over the real routes: the reasons with their time, a page that shows an older check cannot
// approve, a stopped video needs a separate word, and a video may be taken back.
func TestVerdictStudioOverHTTP(t *testing.T) {
	s, request, topic, _ := workbench(t)
	ctx, store, now := context.Background(), s.opts.Store, time.Now()
	v, err := store.CreateStoryboard(ctx, topic, db.Storyboard{Script: strings.ReplaceAll(bareScript, "%TOPIC%", topic.ID), Preset: monetize.Short40, Hold: true, AngleTitle: "Quiet escape",
		Text: &db.ScriptText{OrderKey: "k", Review: `{"critic":"m"}`}}, now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	film := filepath.Join(s.opts.Root, "temp", "film.mp4")
	if err := os.MkdirAll(filepath.Dir(film), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(film, []byte("film"), 0o600); err != nil {
		t.Fatal(err)
	}
	judge := func(level string) {
		t.Helper()
		if _, err := store.Writer().Exec("UPDATE variants SET status='VALIDATING',storyboard_hold=0,video_path=?,worker_boot_id='w' WHERE id=?", film, v.ID); err != nil {
			t.Fatal(err)
		}
		script, evidence, err := store.VideoTexts(ctx, v.ID)
		if err != nil {
			t.Fatal(err)
		}
		r := pipeline.FinalReport{Verdict: verdict.Judge([]verdict.Finding{{Code: "card", Criterion: verdict.Facts, Level: level, Scene: 2, At: 6400, Why: "На картці 08:00 замість 09:00", By: "vision", Action: verdict.Redraw}}), Critic: "local"}
		raw, _ := json.Marshal(r)
		if _, err := store.CompleteReview(ctx, v.ID, db.Completion{QC: db.QCPassed, Report: "{}", Boot: "w", Decision: &db.Decision{Video: db.FileSHA256(film), Script: script, Evidence: evidence,
			Rules: r.Rules, State: r.State, Score: r.Score, Checked: r.Checked, Report: raw}}, now); err != nil {
			t.Fatal(err)
		}
	}
	open := func() pipeline.ReviewView {
		t.Helper()
		var node struct {
			Output struct {
				Selected struct {
					Review pipeline.ReviewView `json:"review"`
				} `json:"selected"`
			} `json:"output"`
			Settings map[string]any `json:"settings"`
		}
		body := request("GET", "/api/studio/node?type=qc&brand_id="+url.QueryEscape(topic.BrandID)+"&brand="+url.QueryEscape(topic.BrandID)+"&variant="+v.ID, nil, 200)
		if err := json.Unmarshal([]byte(body), &node); err != nil || node.Settings["auto_editor"] == nil {
			t.Fatal(err, body)
		}
		return node.Output.Selected.Review
	}

	judge(verdict.Must)
	first := open()
	if first.Decision == nil || first.Decision.State != verdict.Fix || first.Stale != "" || first.Decision.Findings[0].At != 6400 || first.Revision == "" {
		t.Fatalf("%+v", first)
	}
	judge(verdict.Block)
	last := open()
	if last.ID == first.ID || last.Decision.State != verdict.Stop || len(last.History) != 2 {
		t.Fatalf("%+v", last)
	}
	path := "/api/variants/" + v.ID
	if got := request("GET", path+"/review", nil, 200); !strings.Contains(got, `"state":"stop"`) || strings.Contains(got, "film.mp4") {
		t.Fatal(got)
	}
	request("GET", "/api/variants/none/review", nil, 404)
	// A question of the bot and a list keep the check they were built on.
	list := func() int64 {
		t.Helper()
		got, err := s.opts.Store.GetVariantView(context.Background(), v.ID)
		if err != nil {
			t.Fatal(err)
		}
		return got.CheckID
	}
	if list() != last.ID {
		t.Fatal("the list names another check", list(), last.ID)
	}
	if q, _, problem := s.telegramBind(context.Background(), "/approve", []string{v.ID}); q != "" || problem == "" {
		t.Fatal("the bot offered to approve a stopped video", q)
	}
	for _, blind := range []any{nil, map[string]any{}, map[string]any{"force": true}, map[string]any{"seen": 0, "force": true}} {
		request("POST", path+"/approve", blind, 409)
	}
	request("POST", path+"/approve", map[string]any{"seen": first.ID, "force": true}, 409)
	request("POST", path+"/approve", map[string]any{"seen": last.ID}, 409)
	request("POST", path+"/approve", map[string]any{"seen": last.ID, "force": true}, 200)
	if got := open(); got.Approval != db.ApprovedForce {
		t.Fatal(got.Approval)
	}
	request("POST", path+"/hold", map[string]any{}, 200)
	if got := open(); got.Approval != "" {
		t.Fatal(got.Approval)
	}
	request("POST", "/api/studio/recheck", map[string]any{"variant_id": v.ID, "revision": last.Revision}, 409)
	request("POST", "/api/studio/recheck", map[string]any{"variant_id": "../x", "revision": "a"}, 400)
	request("POST", "/api/variants/none/hold", map[string]any{}, 409)

	save := func(kind string, settings map[string]any, status int) {
		t.Helper()
		request("PUT", "/api/studio/node/settings", map[string]any{"type": kind, "brand_id": topic.BrandID, "settings": settings}, status)
	}
	save("qc", map[string]any{"auto_editor": true}, 200)
	save("script", map[string]any{"use_feedback": false}, 200)
	save("qc", map[string]any{"use_feedback": false}, 400)
	save("qc", map[string]any{"auto_editor": "yes"}, 400)
	if r, err := store.GetEditorRules(ctx, topic.BrandID); err != nil || !r.Auto || r.Feedback {
		t.Fatal(r, err)
	}

	if got := request("GET", "/api/analytics/formats?brand="+topic.BrandID, nil, 200); !strings.Contains(got, `"min_sample":10`) || !strings.Contains(got, `"no_source"`) {
		t.Fatal(got)
	}
	request("GET", "/api/analytics/formats?brand=../x", nil, 400)
	if got := request("GET", "/api/economics/videos", nil, 200); !strings.Contains(got, `"per_accepted":null`) {
		t.Fatal(got)
	}
	request("GET", "/api/economics/videos?month=x", nil, 400)

	p, err := store.BuildVideoPassport(ctx, v.ID)
	if err != nil || p.Decision == nil || p.Decision.State != verdict.Stop || p.Decision.Reasons[0].Code != "card" {
		t.Fatalf("%+v %v", p.Decision, err)
	}
	if raw, _ := json.Marshal(p.Decision); strings.Contains(string(raw), "08:00") || strings.Contains(string(raw), "film.mp4") {
		t.Fatal("private wording is in the package:", string(raw))
	}
}
