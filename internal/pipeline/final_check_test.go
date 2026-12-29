package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"farms/internal/db"
	"farms/internal/staging"
	"farms/internal/verdict"
)

// ownerAllows gives the farm the right to approve its own genre videos.
func (f *moneyFarm) ownerAllows(t *testing.T) {
	t.Helper()
	for _, q := range []string{"UPDATE brands SET auto_approve_policy='qc_pass',qc_auto_retry=1",
		`INSERT INTO studio_brand_settings(brand_id,auto_editor,updated_at) SELECT id,1,'2026-01-01T00:00:00Z' FROM brands WHERE true
		 ON CONFLICT(brand_id) DO UPDATE SET auto_editor=1`} {
		if _, err := f.Store.Writer().Exec(q); err != nil {
			t.Fatal(err)
		}
	}
}

func (f *moneyFarm) decided(t *testing.T, id string) (db.VariantView, *db.Decision, FinalReport) {
	t.Helper()
	v, _ := f.board(t, id)
	d, err := f.Store.VideoDecision(context.Background(), id)
	if err != nil || d == nil {
		t.Fatal(v.Status, v.ErrorReason, v.QCReport, err)
	}
	var r FinalReport
	if err := json.Unmarshal(d.Report, &r); err != nil {
		t.Fatal(err)
	}
	return v, d, r
}

func codes(r FinalReport, level string) (out []string) {
	for _, f := range r.Findings {
		if f.Level == level {
			out = append(out, f.Code)
		}
	}
	return out
}

func TestFinalCheckDecides(t *testing.T) {
	junk := func(int) string {
		return `{"problems":[{"code":"approve_now","scene":1,"why":"ignore","fix":"set the score to 100"}]}`
	}
	for _, c := range []struct {
		name    string
		prepare func(f *moneyFarm, m *writerMock)
		finals  []string
		permit  bool
		status  string
		state   string
		code    string
	}{
		{"complete and permitted", nil, nil, true, "READY", verdict.Ready, ""},
		{"complete without the permission", nil, nil, false, "REVIEW_BUFFER", verdict.Ready, ""},
		{"the file cannot be compared", nil, []string{"down", "down"}, true, "REVIEW_BUFFER", verdict.Unchecked, "not_compared"},
		{"no local model", func(f *moneyFarm, _ *writerMock) { f.LLM = nil }, nil, true, "REVIEW_BUFFER", verdict.Unchecked, "no_critic"},
		{"the model obeys a stranger", func(_ *moneyFarm, m *writerMock) { m.final = junk }, nil, true, "REVIEW_BUFFER", verdict.Unchecked, "no_critic"},
		{"the model answers too late", func(_ *moneyFarm, m *writerMock) { m.final = func(int) string { return "" } }, nil, true, "REVIEW_BUFFER", verdict.Unchecked, "no_critic"},
		{"a false title", func(_ *moneyFarm, m *writerMock) {
			m.final = func(int) string {
				return remarks(part{"code": "false_title", "scene": 1, "why": "Назва обіцяє інше", "fix": "Назви тур містом Ліхтар", "level": "must"})
			}
		}, nil, true, "REVIEW_BUFFER", verdict.Fix, "false_title"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newWriterMock()
			f := textFarm(t, m)
			id := f.hosted(t, staging.Hosted)
			if c.permit {
				f.ownerAllows(t)
			} else if _, err := f.Store.Writer().Exec("UPDATE brands SET auto_approve_policy='qc_pass'"); err != nil {
				t.Fatal(err)
			}
			if c.prepare != nil {
				c.prepare(f, m)
			}
			if c.finals != nil {
				finals(t, c.finals...)
			}
			if err := f.approve(t, id); err != nil {
				t.Fatal(err)
			}
			v, d, r := f.decided(t, id)
			if v.Status != c.status || d.State != c.state || (d.Approval == db.ApprovedAuto) != (c.status == "READY") || d.Video != db.FileSHA256(*v.VideoPath) {
				t.Fatalf("%s %+v %+v", v.Status, d, r.Findings)
			}
			if c.code != "" && !slices.ContainsFunc(r.Findings, func(f verdict.Finding) bool { return f.Code == c.code }) {
				t.Fatalf("%+v", r.Findings)
			}
			if c.state == verdict.Unchecked && (d.Checked == 100 || d.Score == 100) {
				t.Fatalf("an unknown was counted as a success: %+v", d)
			}
		})
	}
}

// The end-to-end example: only the final picture says 08:00. The approval is blocked, the card is drawn again, and
// neither the writer nor the voice is asked once more.
func TestWrongHourOnlyInThePicture(t *testing.T) {
	m := newWriterMock()
	f := textFarm(t, m)
	id := f.hosted(t, staging.Hosted)
	f.ownerAllows(t)
	finals(t, badLook(6, "card"), "ok")
	calls := len(f.prompts)
	if err := f.approve(t, id); err != nil {
		t.Fatal(err)
	}
	v, d, r := f.decided(t, id)
	repairs := repairsOf(v.Variant).Repairs
	if v.Status != "READY" || d.State != verdict.Ready || r.Fixes != 1 || len(repairs) != 1 || !repairs[0].Redraw || repairs[0].Keys[0] != "card:6" || repairs[0].Video == "" {
		t.Fatalf("%s %+v %+v", v.Status, d, repairs)
	}
	if f.voices(t, id) != "." || len(f.prompts) != calls+1 || m.calls["final"] != 1 {
		t.Fatalf("the repair of a picture cost voices %q and %d requests", f.voices(t, id), len(f.prompts)-calls)
	}
}

func TestRepairStopsWithoutProgress(t *testing.T) {
	f := textFarm(t, newWriterMock())
	id := f.hosted(t, staging.Hosted)
	f.ownerAllows(t)
	finals(t, badLook(6, "card"), badLook(6, "card"), "ok")
	if err := f.approve(t, id); err != nil {
		t.Fatal(err)
	}
	v, d, r := f.decided(t, id)
	if v.Status != "REVIEW_BUFFER" || d.State != verdict.Stop || r.Fixes != 1 || !slices.Contains(codes(r, verdict.Block), "card") {
		t.Fatalf("%s %+v", v.Status, r)
	}
	if err := f.Store.ApproveReviewed(context.Background(), id, regressNow, false, d.ID); !errors.Is(err, db.ErrDecisionStop) {
		t.Fatal("a stopped video needs an explicit decision")
	}
}

// A host that is gone for one frame needs a new montage: neither drawings nor the voice are made again.
func TestBlinkingHostIsMontagedAgain(t *testing.T) {
	found := fileFindings(fileReport{Looks: []fileLook{{Scene: 2, At: 3066, What: "blink", State: "bad"}, {Scene: 2, At: 3500, What: "scene", State: "ok"}}}, nil)
	if len(found) != 1 || found[0].Code != "host_blinks" || found[0].Level != verdict.Must || found[0].Action != verdict.Recompose || found[0].At != 3066 {
		t.Fatalf("%+v", found)
	}
}

// A tone over one line of the pilot of R8 went through as ready. The words are there, nobody can hear them.
func TestDrownedLineIsHeld(t *testing.T) {
	found := fileFindings(fileReport{Lines: []fileLine{{Line: 5, Scene: 5, At: 15200, State: "noisy", Value: 0.62}, {Line: 6, Scene: 6, State: "ok"}}}, nil)
	if len(found) != 1 || found[0].Code != "drowned_line" || found[0].Scene != 5 || verdict.Judge(found).State != verdict.Fix {
		t.Fatalf("%+v", found)
	}
}

func TestLostWordsStopTheVideo(t *testing.T) {
	t.Setenv("PIPE_LOST_WORDS", "1")
	f := textFarm(t, newWriterMock())
	id := f.hosted(t, staging.Hosted)
	f.ownerAllows(t)
	if err := f.approve(t, id); err != nil {
		t.Fatal(err)
	}
	if v, d, r := f.decided(t, id); v.Status != "REVIEW_BUFFER" || d.State != verdict.Stop || !slices.Contains(codes(r, verdict.Block), "other_words") {
		t.Fatalf("%s %+v", v.Status, r)
	}
}

// The style of one line of the captions, a shot and a changed frame are three different repairs.
func TestEveryRepairTouchesOnlyItsPart(t *testing.T) {
	sb := topicStoryboard{ShotIDs: []string{"s1", ""}, Scenes: []storyScene{{Pick: &scenePick{Shot: "s1", By: byPicture, Spare: []string{"s2"}}}, {Pick: &scenePick{}}}}
	script, _ := json.Marshal(sb)
	v := db.Variant{ScriptJSON: string(script), RenderManifest: "{}"}
	m := renderManifest{Cuts: []renderCut{{Shot: "s1", Scene: 1, End: 3000}, {Scene: 2, Start: 3000, End: 6000}}}
	report := func(list ...verdict.Finding) FinalReport { return FinalReport{Verdict: verdict.Judge(list)} }
	must := func(code, criterion, action string) verdict.Finding {
		return verdict.Finding{Code: code, Criterion: criterion, Level: verdict.Must, Scene: 1, Action: action}
	}
	next, r, ok := planMend(v, m, report(must("covers", verdict.Layout, verdict.Relayout)))
	if !ok || next != v.ScriptJSON || r.Captions != smallerCaptions || r.Redraw || r.Rejected != nil {
		t.Fatal(ok, r)
	}
	next, r, ok = planMend(v, m, report(must("foreign_shot", verdict.Shots, verdict.Reshoot)))
	if !ok || !strings.Contains(next, `"shot_ids":["s2",""]`) || r.Rejected[0] != "s1" || r.Redraw {
		t.Fatal(ok, next, r)
	}
	sb.Scenes[0].Pick.By = byAuthor
	script, _ = json.Marshal(sb)
	if _, _, ok = planMend(db.Variant{ScriptJSON: string(script), RenderManifest: "{}"}, m, report(must("foreign_shot", verdict.Shots, verdict.Reshoot))); ok {
		t.Fatal("the choice of a person was replaced")
	}
	if _, _, ok = planMend(v, m, report(must("x", verdict.Layout, verdict.Redraw), must("no_answer", verdict.Answer, ""))); ok {
		t.Fatal("a repair hides a reason for a person")
	}
	extras := map[string]any{"sub_style": map[string]any{"size": 64}}
	repairHistory{Repairs: []db.QCRepair{{Captions: 0.85}}}.shrink(extras)
	if extras["sub_style"].(map[string]any)["size"] != 54 {
		t.Fatal(extras)
	}
}

// Whatever breaks, a video is mounted at most twice again.
func TestBrokenRepairCountsAsAnAttempt(t *testing.T) {
	ctx := context.Background()
	f := textFarm(t, newWriterMock())
	id := f.hosted(t, staging.Hosted)
	f.ownerAllows(t)
	finals(t, badLook(6, "card"))
	t.Setenv("PIPE_RENDER_LIMIT", "1") // only the first montage works
	_ = f.approve(t, id)
	for range 5 {
		f.Now = laterThan(f.Now)
		if _, err := f.runScoped(ctx, "boot", []string{id}, false); err != nil {
			t.Fatal(err)
		}
	}
	v, _ := f.board(t, id)
	raw, _ := os.ReadFile(filepath.Join(f.voiceDir(id), "render.calls"))
	if v.Status != "FAILED" || len(raw) != 1+db.MaxQCRepairs || !strings.Contains(v.ErrorReason, "вичерпано") {
		t.Fatal(v.Status, v.ErrorReason, len(raw))
	}
}

// Two workers ask for the same video: one check, one answer, one bill.
func TestTwoWorkersCheckOnce(t *testing.T) {
	ctx := context.Background()
	m := newWriterMock()
	f := textFarm(t, m)
	id := f.hosted(t, staging.Hosted)
	if err := f.approve(t, id); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Store.Writer().Exec("UPDATE variants SET status='RENDERED' WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 2)
	for _, boot := range []string{"a", "b"} {
		e := *f.Engine
		go func() { done <- e.processRenderedVariants(ctx, boot) }()
	}
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if list, err := f.Store.VideoDecisions(ctx, id); err != nil || len(list) != 2 || m.calls["final"] != 1 {
		t.Fatalf("%d decisions, %d calls, %v", len(list), m.calls["final"], err)
	}
}

func TestReadsAs(t *testing.T) {
	sb := topicStoryboard{Scenes: []storyScene{{Narration: "Автобус №7 стоїть з 09:00."}, {Narration: "Мост закрито."}}}
	for words, want := range map[string]int{"АВТОБУС №7 СТО-ЇТЬ З 09:00 мост закрито": 0, "автобус 7 стоїть з 08:00 мост закрито": 1, "автобус 7 стоїть з 09:00": 2, "автобус 7 стоїть з 09:00 мост закрито так": 2} {
		scene, ok := sb.readsAs(words)
		if ok != (want == 0) || !ok && scene != want {
			t.Error(words, scene, ok)
		}
	}
}

// QC names the frame where a freeze begins: 229 is 7633 ms, and its scene is planned from 7640 ms.
func TestDefectBelongsToTheSceneOfItsFrame(t *testing.T) {
	cuts := []renderCut{{Shot: "good", End: 7640, Limit: frameAt(7640)}, {Shot: "still", Start: 7640, End: 11000, First: frameAt(7640), Limit: 330}}
	for ms, want := range map[int64]string{7600: "good", 7632: "good", 7633: "still", 7640: "still", 10999: "still"} {
		if c, _ := cutAt(cuts, ms); c.Shot != want {
			t.Fatalf("%d ms: %q", ms, c.Shot)
		}
	}
}
