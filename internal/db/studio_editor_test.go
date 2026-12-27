package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"farms/internal/verdict"
)

func TestEditorRulesAreOffUntilTheOwnerAllows(t *testing.T) {
	s, b := openTopicStore(t)
	ctx := context.Background()
	if r, err := s.GetEditorRules(ctx, b.ID); err != nil || r.Auto || !r.Feedback {
		t.Fatal(r, err)
	}
	if err := s.ApplyStudioPatch(ctx, b.ID, StudioPatch{Editor: json.RawMessage(`{"auto_editor":true}`)}, decided); err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyStudioPatch(ctx, b.ID, StudioPatch{Editor: json.RawMessage(`{"use_feedback":false}`)}, decided); err != nil {
		t.Fatal(err)
	}
	if r, err := s.GetEditorRules(ctx, b.ID); err != nil || !r.Auto || r.Feedback {
		t.Fatal(r, err)
	}
	if err := s.ApplyStudioPatch(ctx, b.ID, StudioPatch{Editor: json.RawMessage(`{"auto_editor":"так"}`)}, decided); err == nil {
		t.Fatal("a wrong value was saved")
	}
}

// Looking again and taking an approval back never touch a planned video, and both forget the old approval.
func TestCheckAgainAndKeepInReview(t *testing.T) {
	f := newDecisionFarm(t)
	ctx := context.Background()
	f.exec(`INSERT INTO studio_brand_settings(brand_id,auto_editor,updated_at) VALUES(?,1,'2027-01-01T00:00:00Z')`, f.brand)
	if got := f.finish(Completion{QC: QCPassed, Approve: true, Decision: f.decision(verdict.Ready, 96, 100)}); got != "READY" {
		t.Fatal(got)
	}
	if err := f.KeepInReview(ctx, "v1", decided); err != nil || f.status() != "REVIEW_BUFFER" {
		t.Fatal(f.status(), err)
	}
	if d, _ := f.VideoDecision(ctx, "v1"); d.Approval != "" {
		t.Fatal("the approval has stayed", d.Approval)
	}
	if err := f.CheckDelivery(ctx, Delivery{VariantID: "v1", VideoPath: f.video}, decided); !errors.Is(err, ErrNotApproved) {
		t.Fatal(err)
	}
	view, err := f.GetVariantView(ctx, "v1")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.ReopenCheck(ctx, view.Variant, decided); err != nil || f.status() != "RENDERED" {
		t.Fatal(f.status(), err)
	}
	if err := f.ReopenCheck(ctx, view.Variant, decided); err == nil {
		t.Fatal("a stale page has started another check")
	}
	f.exec("UPDATE variants SET status='READY'")
	f.exec(`INSERT INTO platform_accounts(id,brand_id,platform,handle,execution_mode,account_status,created_at,updated_at) VALUES('a1',?1,'youtube','@x','manual_outbox','ACTIVE',?2,?2)`, f.brand, FormatTime(decided))
	f.exec(`INSERT INTO publications(id,variant_id,account_id,platform,status,scheduled_at,created_at,updated_at) VALUES('p1','v1','a1','youtube','SCHEDULED','2027-03-04T09:00:00Z','2027-01-01T00:00:00Z','2027-01-01T00:00:00Z')`)
	if err := f.KeepInReview(ctx, "v1", decided); err == nil {
		t.Fatal("a planned video went back to review")
	}
	if view, err = f.GetVariantView(ctx, "v1"); err != nil {
		t.Fatal(err)
	}
	if err := f.ReopenCheck(ctx, view.Variant, decided); err == nil {
		t.Fatal("a planned video is checked again")
	}
}

func TestAcceptedCostKeepsUnknownPricesUnknown(t *testing.T) {
	f := newDecisionFarm(t)
	ctx := context.Background()
	month, at := "2026-03", time.Date(2026, 3, 9, 9, 0, 0, 0, time.UTC)
	f.exec("UPDATE variants SET created_at=?", FormatTime(at))
	call := func(micro *int64, local, ok bool) {
		t.Helper()
		in, out := int64(100), int64(20)
		u := Usage{Model: "m", At: at, Local: local, Success: ok, Micro: micro}
		if ok {
			u.Input, u.Output = &in, &out
		}
		if err := f.RecordUsage(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	read := func() AcceptedCost {
		t.Helper()
		c, err := f.AcceptedCost(ctx, month)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	paid, free := int64(900), int64(0)
	call(&paid, false, true)
	call(&free, true, false)
	if err := f.RecordCacheHit(ctx, "job", "v1", at); err != nil {
		t.Fatal(err)
	}
	if c := read(); c.PerMicro != nil || c.TotalMicro == nil || *c.TotalMicro != 900 || c.Videos != 1 || c.Accepted != 0 || c.Refused != 1 || c.CacheHits != 1 || *c.Tokens != 120 {
		t.Fatalf("without an accepted video there is no price of one: %+v", c)
	}
	f.exec("UPDATE variants SET status='READY',duration_sec=40")
	if c := read(); c.PerMicro == nil || *c.PerMicro != 900 || c.Seconds != 40 {
		t.Fatalf("%+v", c)
	}
	call(nil, false, true)
	if c := read(); c.PerMicro != nil || c.TotalMicro != nil || c.Unpriced != 1 {
		t.Fatalf("an unknown price became a number: %+v", c)
	}
	if u, err := f.VideoUsage(ctx, "v1"); err != nil || u.CacheHits != 1 || u.Tokens != nil || u.CostMicro != nil {
		t.Fatalf("%+v %v", u, err)
	}
	if _, err := f.AcceptedCost(ctx, "soon"); err == nil {
		t.Fatal("a wrong month was read")
	}
}

// Ten workers ask for tokens at the same time. The daily limit and the limit of one video hold together.
func TestTokenLimitsHoldUnderParallelRequests(t *testing.T) {
	s, _ := openTopicStore(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	var lock sync.Mutex
	byJob := map[string]int64{}
	for i := range 10 {
		wg.Go(func() {
			job := fmt.Sprint("video", i%2)
			if _, err := s.ReserveTokens(ctx, decided, job, 100, 500, 300); err == nil {
				lock.Lock()
				byJob[job] += 100
				lock.Unlock()
			} else if !errors.Is(err, ErrDailyTokens) && !errors.Is(err, ErrVideoTokens) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if sum := byJob["video0"] + byJob["video1"]; sum != 500 || byJob["video0"] > 300 || byJob["video1"] > 300 {
		t.Fatal(byJob)
	}
}

// Videos are compared only with public videos of the same age, genre and platform, one trait at a time.
func TestFormatResultsCompareEqualVideos(t *testing.T) {
	f := newDecisionFarm(t)
	ctx := context.Background()
	f.exec(`INSERT INTO platform_accounts(id,brand_id,platform,handle,execution_mode,account_status,created_at,updated_at) VALUES('a1',?1,'youtube','@x','manual_outbox','ACTIVE',?2,?2)`, f.brand, FormatTime(decided))
	posted := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	clips := 10
	post := func(id, hook, visibility string, views int64, hours int, retention *int64) {
		t.Helper()
		f.exec(`INSERT INTO source_clips(id,source_id,start_ms,end_ms,status,created_at,updated_at) VALUES('clip_'||?1,'src_t1',?2,?2+1,'READY',?3,?3)`, id, clips, FormatTime(posted))
		clips++
		f.exec(`INSERT INTO variants(id,clip_id,brand_id,recipe_id,language,status,script_json,render_manifest,duration_sec,created_at,updated_at)
 VALUES(?1,'clip_'||?1,?,'topic_autopilot','uk-UA','READY',?,'{"voice":"lada","mascot":"robot","cuts":[{},{},{},{}]}',20,'2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`,
			id, f.brand, `{"genre":"news","show_style":"mixed","hook_text":"`+hook+`"}`)
		f.exec(`INSERT INTO publications(id,variant_id,account_id,platform,status,studio_visibility,scheduled_at,published_at,post_url,created_at,updated_at) VALUES('p'||?1,?1,'a1','youtube','PUBLISHED',?2,?3,?3,'https://x/'||?1,?3,?3)`,
			id, visibility, FormatTime(posted))
		f.exec(`INSERT INTO publication_metrics(publication_id,views,collected_at,origin,retention_bp) VALUES('p'||?,?,?,'owner',?)`, id, views, FormatTime(posted.Add(time.Duration(hours)*time.Hour)), retention)
	}
	read := func() FormatResults {
		t.Helper()
		out, err := f.FormatResults(ctx, f.brand)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	for i := range 10 {
		post(fmt.Sprint("q", i), "Чому?", "public", int64(900+10*i), 24, nil)
	}
	for i := range 9 {
		post(fmt.Sprint("s", i), "Ось так.", "public", int64(100+i), 24, nil)
	}
	post("private", "Ось так.", "private", 5, 24, nil)
	post("late", "Ось так.", "public", 5, 40, nil)
	day := read().Ages[0]
	if len(day.Views) != 1 || day.Views[0].State != "few" || day.Views[0].Diff != nil {
		t.Fatalf("a winner with nine videos: %+v", day.Views)
	}
	if g := day.Groups; len(g) != 1 || g[0].Videos != 19 || g[0].Retention != nil || *g[0].Views != 900 {
		t.Fatalf("%+v", g)
	}
	half := int64(5400)
	post("s9", "Ось так.", "public", 101, 24, &half)
	out := read()
	day = out.Ages[0]
	if r := day.Views[0]; r.State != "better" || r.Trait != "hook" || r.B.Value != "question" || *r.Low <= 0 || out.Skipped != 1 {
		t.Fatalf("%+v skipped %d", r, out.Skipped)
	}
	if g := day.Groups[0]; g.Measured != 1 || *g.Retention != 5400 || len(day.Retention) != 0 || len(out.NoSource) == 0 {
		t.Fatalf("%+v", g)
	}
	if hint, err := f.Feedback(ctx, f.brand); err != nil || !strings.Contains(hint, "larger than chance") || strings.Contains(hint, "host") {
		t.Fatal(hint, err)
	}
	if err := f.ApplyStudioPatch(ctx, f.brand, StudioPatch{Editor: json.RawMessage(`{"use_feedback":false}`)}, decided); err != nil {
		t.Fatal(err)
	}
	if hint, err := f.Feedback(ctx, f.brand); err != nil || hint != "" {
		t.Fatal("the hints cannot be switched off:", hint, err)
	}
}
