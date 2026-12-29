package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

var decided = time.Date(2027, 3, 3, 9, 0, 0, 0, time.UTC)

type decisionFarm struct {
	*Store
	t     *testing.T
	brand string
	video string
}

const (
	storyText = `{"genre":"news","show_style":"mixed","hook_text":"№7","shot_ids":["s1"],"scenes":[{}]}`
	freshNews = `{"kind":"news","valid_until":"2027-03-03T10:00:00Z"}`
)

// newDecisionFarm has one genre video that a worker is checking right now.
func newDecisionFarm(t *testing.T) decisionFarm {
	t.Helper()
	s, b := openTopicStore(t)
	f := decisionFarm{s, t, b.ID, filepath.Join(t.TempDir(), "video.mp4")}
	if err := os.WriteFile(f.video, []byte("the film"), 0o600); err != nil {
		t.Fatal(err)
	}
	ts := FormatTime(decided)
	f.exec(`INSERT INTO topics(id,brand_id,query,language,created_at,updated_at) VALUES('t1',?1,'bus','uk-UA',?2,?2)`, b.ID, ts)
	f.exec(`INSERT INTO sources(id,url,origin_platform,external_id,status,created_at,updated_at) VALUES('src_t1','topic://t1','topic','t1','CLIPPED',?1,?1)`, ts)
	f.exec(`INSERT INTO source_clips(id,source_id,start_ms,end_ms,status,created_at,updated_at) VALUES('c1','src_t1',0,1,'READY',?1,?1)`, ts)
	f.exec(`INSERT INTO variants(id,clip_id,brand_id,recipe_id,language,status,video_path,script_json,render_manifest,worker_boot_id,locked_at,created_at,updated_at)
 VALUES('v1','c1',?1,'topic_autopilot','uk-UA','VALIDATING',?2,?3,'{"mascot":"robot","tts_engine":"piper","encoder":"libx264","cuts":[{},{}],"punch_ins":1}','w1',?4,?4,?4)`,
		b.ID, f.video, storyText, ts)
	f.exec(`INSERT INTO variant_research(variant_id,evidence) VALUES('v1',?)`, freshNews)
	return f
}

func (f decisionFarm) exec(q string, args ...any) {
	f.t.Helper()
	if err := f.WithWriteTx(context.Background(), func(c *sql.Conn) error {
		_, err := c.ExecContext(context.Background(), q, args...)
		return err
	}); err != nil {
		f.t.Fatal(q, err)
	}
}

func (f decisionFarm) status() (out string) {
	f.t.Helper()
	if err := f.Reader().QueryRow("SELECT status FROM variants WHERE id='v1'").Scan(&out); err != nil {
		f.t.Fatal(err)
	}
	return out
}

func (f decisionFarm) decision(state string, score, checked int) *Decision {
	return &Decision{Video: FileSHA256(f.video), Script: TextHash(storyText), Evidence: TextHash(freshNews), Rules: "e6.1", State: state, Score: score, Checked: checked}
}

func (f decisionFarm) finish(c Completion) string {
	f.t.Helper()
	c.Report = "{}"
	got, err := f.CompleteReview(context.Background(), "v1", c, decided)
	if err != nil {
		f.t.Fatal(err)
	}
	if got != f.status() {
		f.t.Fatalf("%s is stored as %s", got, f.status())
	}
	return got
}

// A video by its genre is ready by itself only when everything agrees: the file, the score, every check, the policy
// and the permission of the owner.
func TestOnlyACompleteDecisionApproves(t *testing.T) {
	for _, c := range []struct {
		name     string
		permit   bool
		approve  bool
		qc       string
		decision func(f decisionFarm) *Decision
		want     string
	}{
		{"everything agrees", true, true, QCPassed, func(f decisionFarm) *Decision { return f.decision("ready", 92, 100) }, "READY"},
		{"no permission", false, true, QCPassed, func(f decisionFarm) *Decision { return f.decision("ready", 92, 100) }, "REVIEW_BUFFER"},
		{"another policy", true, false, QCPassed, func(f decisionFarm) *Decision { return f.decision("ready", 92, 100) }, "REVIEW_BUFFER"},
		{"technical fault", true, true, QCFailed, func(f decisionFarm) *Decision { return f.decision("ready", 92, 100) }, "REVIEW_BUFFER"},
		{"99 and a critical fault", true, true, QCPassed, func(f decisionFarm) *Decision { return f.decision("stop", 99, 100) }, "REVIEW_BUFFER"},
		{"something was not checked", true, true, QCPassed, func(f decisionFarm) *Decision { return f.decision("unchecked", 85, 85) }, "REVIEW_BUFFER"},
		{"ready without a full check", true, true, QCPassed, func(f decisionFarm) *Decision { return f.decision("ready", 85, 85) }, "REVIEW_BUFFER"},
		{"nobody has checked", true, true, QCPassed, func(decisionFarm) *Decision { return nil }, "REVIEW_BUFFER"},
		{"no fingerprint of the file", true, true, QCPassed, func(f decisionFarm) *Decision {
			d := f.decision("ready", 92, 100)
			d.Video = ""
			return d
		}, "REVIEW_BUFFER"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newDecisionFarm(t)
			if c.permit {
				f.exec(`INSERT INTO studio_brand_settings(brand_id,auto_editor,updated_at) VALUES(?,1,?)`, f.brand, FormatTime(decided))
			}
			if got := f.finish(Completion{QC: c.qc, Approve: c.approve, Decision: c.decision(f), Boot: "w1"}); got != c.want {
				t.Fatal(got)
			}
			d, err := f.VideoDecision(context.Background(), "v1")
			if err != nil || d != nil && (d.Approval == ApprovedAuto) != (c.want == "READY") {
				t.Fatalf("%+v %v", d, err)
			}
		})
	}
}

// The script or the sources changed while the file was being checked: the answer is about another video.
func TestAChangeDuringTheCheckAsksForAnotherOne(t *testing.T) {
	for _, change := range []string{
		`UPDATE variants SET script_json='{"genre":"news","hook_text":"інший"}' WHERE id='v1'`,
		`UPDATE variant_research SET evidence='{"kind":"news","valid_until":"2027-03-03T11:00:00Z"}' WHERE variant_id='v1'`,
	} {
		f := newDecisionFarm(t)
		f.exec(change)
		if got := f.finish(Completion{QC: QCPassed, Approve: true, Decision: f.decision("ready", 95, 100), Boot: "w1"}); got != "RENDERED" {
			t.Fatal(got)
		}
		if d, _ := f.VideoDecision(context.Background(), "v1"); d != nil {
			t.Fatal("an old answer was kept", d)
		}
	}
	f := newDecisionFarm(t)
	if _, err := f.CompleteReview(context.Background(), "v1", Completion{QC: QCPassed, Report: "{}", Decision: f.decision("ready", 95, 100), Boot: "w2"}, decided); err == nil {
		t.Fatal("another worker owns this check")
	}
}

func TestAPersonApprovesTheVersionTheyHaveSeen(t *testing.T) {
	ctx := context.Background()
	f := newDecisionFarm(t)
	f.finish(Completion{QC: QCPassed, Decision: f.decision("stop", 80, 100)})
	d, err := f.VideoDecision(ctx, "v1")
	if err != nil {
		t.Fatal(err)
	}
	for _, force := range []bool{false, true} {
		if err := f.ApproveReviewed(ctx, "v1", decided, force, 0); !errors.Is(err, ErrDecisionStale) {
			t.Fatal("an approval that names no check passed", err)
		}
	}
	if err := f.ApproveReviewed(ctx, "v1", decided, false, d.ID); !errors.Is(err, ErrDecisionStop) || !strings.Contains(err.Error(), "80") {
		t.Fatal(err)
	}
	if err := f.ApproveReviewed(ctx, "v1", decided, true, d.ID+1); !errors.Is(err, ErrDecisionStale) {
		t.Fatal(err)
	}
	f.exec(`UPDATE variants SET script_json='{"genre":"news"}' WHERE id='v1'`)
	if err := f.ApproveReviewed(ctx, "v1", decided, true, d.ID); !errors.Is(err, ErrDecisionStale) {
		t.Fatal("force does not approve another version", err)
	}
	f.exec(`UPDATE variants SET script_json=? WHERE id='v1'`, storyText)

	// Two windows press the button at the same moment: one of them wins.
	var wg sync.WaitGroup
	won := make([]bool, 2)
	for i := range won {
		wg.Go(func() { won[i] = f.ApproveReviewed(ctx, "v1", decided, true, d.ID) == nil })
	}
	wg.Wait()
	if won[0] == won[1] || f.status() != "READY" {
		t.Fatal(won, f.status())
	}
	if d, _ = f.VideoDecision(ctx, "v1"); d.Approval != ApprovedForce {
		t.Fatalf("%+v", d)
	}
}

func TestDeliveryLooksAtTheFileAndItsSources(t *testing.T) {
	ctx := context.Background()
	f := newDecisionFarm(t)
	send := Delivery{VariantID: "v1", VideoPath: f.video, Platform: "youtube"}
	f.finish(Completion{QC: QCPassed, Decision: f.decision("fix", 78, 100)})
	if err := f.CheckDelivery(ctx, send, decided); !errors.Is(err, ErrNotApproved) {
		t.Fatal(err)
	}
	if err := f.ApproveReviewed(ctx, "v1", decided, false, f.seen()); err != nil {
		t.Fatal(err)
	}
	if err := f.CheckDelivery(ctx, send, decided); err != nil {
		t.Fatal(err)
	}

	evening := func() time.Time { return decided.Add(9 * time.Hour) }
	if err := f.ClearDelivery(ctx, send, evening, nil); !errors.Is(err, ErrEvidenceOld) {
		t.Fatal("the news of the morning went out in the evening", err)
	}
	down := func(context.Context, string) error { return errors.New("пошук не відповів") }
	if err := f.ClearDelivery(ctx, send, evening, down); !errors.Is(err, ErrEvidenceOld) {
		t.Fatal(err)
	}
	changed := func(context.Context, string) error { return ErrFactsChanged }
	if err := f.ClearDelivery(ctx, send, evening, changed); !errors.Is(err, ErrFactsChanged) || errors.Is(err, ErrEvidenceOld) {
		t.Fatal(err)
	}
	// The same facts in fresh sources keep the approval of the person.
	next := `{"kind":"news","valid_until":"2027-03-03T20:00:00Z"}`
	f.exec(`INSERT INTO topic_research(topic_id,revision,settings,cache_key,report) VALUES('t1',2,'{}','k',?)`, next)
	renew := func(ctx context.Context, id string) error {
		return f.RebindResearch(ctx, "t1", id, json.RawMessage(freshNews), &ResearchSnapshot{Revision: 2, Evidence: json.RawMessage(next)})
	}
	if err := f.ClearDelivery(ctx, send, evening, renew); err != nil {
		t.Fatal(err)
	}
	if list, err := f.VideoDecisions(ctx, "v1"); err != nil || len(list) != 2 || list[0].Approval != ApprovedManual || list[0].Evidence != TextHash(next) || list[1].Evidence != TextHash(freshNews) {
		t.Fatalf("%+v %v", list, err)
	}

	if err := os.WriteFile(f.video, []byte("another film"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := f.CheckDelivery(ctx, send, evening()); !errors.Is(err, ErrNotApproved) {
		t.Fatal("another file went out under an old approval", err)
	}
}

// seen is the check a person looks at now.
func (f *decisionFarm) seen() int64 {
	d, err := f.VideoDecision(context.Background(), "v1")
	if err != nil || d == nil {
		f.t.Fatal(d, err)
	}
	return d.ID
}

func TestPublicationKeepsWhatItWasMadeOf(t *testing.T) {
	ctx := context.Background()
	f := newDecisionFarm(t)
	f.finish(Completion{QC: QCPassed, Decision: f.decision("fix", 78, 100)})
	if err := f.ApproveReviewed(ctx, "v1", decided, false, f.seen()); err != nil {
		t.Fatal(err)
	}
	ts := FormatTime(decided)
	f.exec(`INSERT INTO platform_accounts(id,brand_id,platform,handle,execution_mode,account_status,created_at,updated_at) VALUES('a9',?1,'youtube','@x','manual_outbox','ACTIVE',?2,?2)`, f.brand, ts)
	f.exec(`INSERT INTO publications(id,variant_id,account_id,platform,scheduled_at,status,created_at,updated_at) VALUES('p1','v1','a9','youtube',?1,'SCHEDULED',?1,?1)`, ts)
	var genre, style, mascot, state, approval string
	var cuts, score int
	read := func() error {
		return f.Reader().QueryRow("SELECT genre,show_style,mascot,state,approval,cuts,score FROM publication_make WHERE publication_id='p1'").
			Scan(&genre, &style, &mascot, &state, &approval, &cuts, &score)
	}
	if err := read(); err != nil || genre != "news" || style != "mixed" || mascot != "robot" || state != "fix" || approval != "manual" || cuts != 2 || score != 78 {
		t.Fatal(genre, style, mascot, state, approval, cuts, score, err)
	}
	err := f.WithWriteTx(ctx, func(c *sql.Conn) error {
		_, err := c.ExecContext(ctx, "UPDATE publication_make SET genre='other'")
		return err
	})
	if err == nil {
		t.Fatal("the make of a publication can be rewritten")
	}
	f.exec("DELETE FROM publication_snapshot")
	f.exec("DELETE FROM publications WHERE id='p1'")
	if err := read(); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
}

// A translated copy of a checked video keeps none of its genre and evidence, and still never approves itself.
func TestCloneOfACheckedVideoWaitsForAPerson(t *testing.T) {
	f := newDecisionFarm(t)
	ts := FormatTime(decided)
	f.exec(`INSERT INTO studio_brand_settings(brand_id,auto_editor,updated_at) VALUES(?,1,?)`, f.brand, ts)
	f.exec(`INSERT INTO source_clips(id,source_id,start_ms,end_ms,status,created_at,updated_at) VALUES('c2','src_t1',1,2,'READY',?1,?1)`, ts)
	f.exec(`INSERT INTO variants(id,clip_id,brand_id,recipe_id,language,status,video_path,script_json,created_at,updated_at)
 VALUES('v2','c2',?1,'topic_autopilot','uk-UA','VALIDATING',?2,'{"hook_text":"копія"}',?3,?3)`, f.brand, f.video, ts)
	f.exec(`INSERT INTO platform_accounts(id,brand_id,platform,handle,execution_mode,account_status,created_at,updated_at) VALUES('a9',?1,'youtube','@x','manual_outbox','ACTIVE',?2,?2)`, f.brand, ts)
	f.exec(`INSERT INTO publications(id,variant_id,account_id,platform,scheduled_at,status,created_at,updated_at) VALUES('p1','v1','a9','youtube',?1,'PUBLISHED',?1,?1)`, ts)
	f.exec(`INSERT INTO variant_replications(id,source_publication_id,source_variant_id,target_brand_id,target_variant_id,target_language,status,created_at,updated_at)
 VALUES('r1','p1','v1',?1,'v2','uk-UA','CREATED',?2,?2)`, f.brand, ts)
	if found, err := f.CheckedClone(context.Background(), "v2"); err != nil || !found {
		t.Fatal(found, err)
	}
	if got, err := f.CompleteVariantQC(context.Background(), "v2", QCPassed, true, "{}", 30, decided); err != nil || got != "REVIEW_BUFFER" {
		t.Fatal(got, err)
	}
	if got := f.finish(Completion{QC: QCPassed, Approve: true, Decision: f.decision("ready", 92, 100)}); got != "READY" {
		t.Fatal("the first video is judged by its own decision", got)
	}
}
