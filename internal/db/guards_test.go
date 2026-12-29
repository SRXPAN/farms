package db

import (
	"errors"
	"strings"
	"testing"
	"time"

	"farms/internal/cloudart"
)

// Every check here stops two people, or a person and a pass, from acting on one row at a time. The page asks the same
// question earlier, so only a change between the page and the write shows whether the write asks too.

// guardedPost gives the farm a ready film with one channel and, when it has a status, a post.
func guardedPost(t *testing.T, status string) decisionFarm {
	t.Helper()
	f := newDecisionFarm(t)
	ts := FormatTime(decided)
	f.exec(`UPDATE variants SET status='READY',qc_status='PASSED',worker_boot_id=NULL,locked_at=NULL`)
	f.exec(`INSERT INTO platform_accounts(id,brand_id,platform,handle,execution_mode,account_status,created_at,updated_at) VALUES('acc',?1,'youtube','@acc','manual_outbox','ACTIVE',?2,?2)`, f.brand, ts)
	if status != "" {
		f.exec(`INSERT INTO publications(id,variant_id,account_id,platform,status,scheduled_at,created_at,updated_at) VALUES('p','v1','acc','youtube',?1,?2,?2,?2)`, status, ts)
	}
	return f
}

func (f decisionFarm) text(q string) (out string) {
	f.t.Helper()
	if err := f.reader.QueryRow(q).Scan(&out); err != nil {
		f.t.Fatal(q, err)
	}
	return out
}

func TestAnotherVersionTakesOnlyTheSeenPlace(t *testing.T) {
	for name, change := range map[string]string{
		"":              "",
		"another time":  "UPDATE variants SET updated_at='2027-03-03T09:00:01Z'",
		"earlier time":  "UPDATE variants SET updated_at='2027-03-03T08:59:59Z'",
		"another text":  "UPDATE variants SET script_json='{}'",
		"another film":  "UPDATE variants SET video_path='other.mp4'",
		"another cover": "UPDATE variants SET cover_path='other.jpg'",
		"a worker":      "UPDATE variants SET worker_boot_id='w2'",
		"a plan":        "UPDATE publications SET status='SCHEDULED'",
		"maybe online":  "UPDATE publications SET commit_point_reached=1",
	} {
		f := guardedPost(t, "FAILED")
		seen, err := f.RevisionRow(t.Context(), "v1")
		if err != nil {
			t.Fatal(err)
		}
		if change != "" {
			f.exec(change)
		}
		to, files := seen, 0
		to.Video = "kept.mp4"
		err = f.SwitchRevision(t.Context(), "v1", seen, to, decided.Add(time.Minute), func() error { files++; return nil })
		film, post := f.text("SELECT video_path FROM variants"), f.text("SELECT status FROM publications")
		if name == "" {
			// The failed post ends: its repeat would send its words with the film that has just come back.
			if err != nil || files != 1 || film != "kept.mp4" || post != "SUPERSEDED" {
				t.Fatal(err, files, film, post)
			}
			continue
		}
		if !errors.Is(err, ErrRevisionChanged) || files != 0 || film == "kept.mp4" || post == "SUPERSEDED" {
			t.Errorf("%s: %v files=%d %s %s", name, err, files, film, post)
		}
	}
}

func TestOnlyAWaitingPostIsCancelled(t *testing.T) {
	seen := FormatTime(decided)
	for name, change := range map[string]string{
		"":             "",
		"moved":        "UPDATE publications SET scheduled_at='2027-03-05T09:00:00.000Z'",
		"maybe online": "UPDATE publications SET commit_point_reached=1",
		"being sent":   "UPDATE publications SET worker_boot_id='browser-p'",
		"sent":         "UPDATE publications SET status='PUBLISHED'",
	} {
		f := guardedPost(t, "SCHEDULED")
		if change != "" {
			f.exec(change)
		}
		err := f.CancelPost(t.Context(), "p", seen, decided)
		if got := f.text("SELECT status FROM publications"); (name == "") != (err == nil) || (name == "") != (got == "CANCELLED") {
			t.Errorf("%q: %s %v", name, got, err)
		}
	}
}

func TestAPlanIsForTheSeenVideo(t *testing.T) {
	for name, c := range map[string]struct {
		change string
		want   error
	}{
		"":             {"", nil},
		"newer":        {"UPDATE variants SET updated_at='2027-03-03T09:00:01Z'", ErrChoiceStale},
		"older":        {"UPDATE variants SET updated_at='2027-03-03T08:59:59Z'", ErrChoiceStale},
		"another text": {"UPDATE variants SET script_json='{}'", ErrChoiceStale},
		"another film": {"UPDATE variants SET video_path='other.mp4'", ErrChoiceStale},
		"maybe online": {"INSERT INTO publications(id,variant_id,account_id,platform,status,commit_point_reached,scheduled_at,created_at,updated_at) VALUES('old','v1','acc','youtube','CANCELLED',1,'t','t','t')", ErrMaybeOnline},
		"planned":      {"INSERT INTO publications(id,variant_id,account_id,platform,status,scheduled_at,created_at,updated_at) VALUES('old','v1','acc','youtube','SCHEDULED','t','t','t')", ErrAlreadyScheduled},
	} {
		f := guardedPost(t, "")
		seen, err := f.GetVariantView(t.Context(), "v1")
		if err != nil {
			t.Fatal(err)
		}
		if c.change != "" {
			f.exec(c.change)
		}
		before := f.text("SELECT count(*) FROM publications")
		_, repeated, err := f.ScheduleChosen(t.Context(), Publication{VariantID: "v1", AccountID: "acc", Platform: "youtube", ScheduledAt: FormatTime(decided.Add(time.Hour))},
			"", seen.Variant, func(ChannelSlots) error { return nil }, decided)
		if after := f.text("SELECT count(*) FROM publications"); !errors.Is(err, c.want) || repeated || (c.want == nil) == (after == before) {
			t.Errorf("%q: %v, posts %s -> %s", name, err, before, after)
		}
	}
}

// A post whose last click may have been pressed is never taken by a worker again, whatever its status says.
func TestAClickedPostIsNotClaimed(t *testing.T) {
	for commit, want := range map[int]bool{0: true, 1: false} {
		f := guardedPost(t, "SCHEDULED")
		f.exec("UPDATE publications SET commit_point_reached=?", commit)
		p := Publication{ID: "p", VariantID: "v1", AccountID: "acc", Platform: "youtube", Status: "SCHEDULED", ScheduledAt: FormatTime(decided)}
		if got, err := f.ClaimDelivery(t.Context(), p, "public", "browser-p", decided); err != nil || got != want {
			t.Errorf("commit %d: %v %v", commit, got, err)
		}
	}
}

// An approval belongs to the text and the evidence it was given for.
func TestAnApprovalEndsWithItsText(t *testing.T) {
	for name, change := range map[string]string{
		"":         "",
		"text":     `UPDATE variants SET script_json='{"genre":"news","hook_text":"інший"}'`,
		"evidence": `UPDATE variant_research SET evidence='{"kind":"news","valid_until":"2027-03-04T10:00:00Z"}'`,
		"approval": "UPDATE video_decisions SET approval=''",
	} {
		f := newDecisionFarm(t)
		f.finish(Completion{QC: QCPassed, Decision: f.decision("fix", 78, 100)})
		if err := f.ApproveReviewed(t.Context(), "v1", decided, false, f.seen()); err != nil {
			t.Fatal(err)
		}
		if change != "" {
			f.exec(change)
		}
		err := f.CheckDelivery(t.Context(), Delivery{VariantID: "v1", VideoPath: f.video, Platform: "youtube"}, decided)
		if name == "" && err != nil || name != "" && !errors.Is(err, ErrNotApproved) {
			t.Errorf("%q: %v", name, err)
		}
	}
}

// The plan was made anew after the copy, and nobody knows whether it went out: the old record of the copy waits as well.
func TestRestoreHoldsTheOldRecordOfAPostInDoubt(t *testing.T) {
	for _, is := range []string{"PUBLISHING", "NEEDS_HUMAN", "ACTION_REQUIRED"} {
		s := emptyFarm(t)
		v := restoreVideo(t, s)
		addPost(t, s, "pub_old", v, "SCHEDULED")
		execSeed(t, s, "UPDATE publications SET scheduled_at=?", FormatTime(time.Now().Add(5*time.Hour)))
		path := copyOf(t, s)
		execSeed(t, s, "UPDATE publications SET status='SUPERSEDED'")
		addPost(t, s, "pub_new", v, is)
		execSeed(t, s, "UPDATE publications SET commit_point_reached=1 WHERE id='pub_new'")
		held, err := s.RestoreFromSnapshot(t.Context(), path)
		if err != nil {
			t.Fatal(is, err)
		}
		// The mark of the last click is what stops a forced plan and a second sending.
		if got := readPost(t, s, "pub_old"); held.Posts != 1 || got.status != "ACTION_REQUIRED" || got.commit != 1 {
			t.Errorf("%s: %+v %+v", is, held, got)
		}
		if _, err := s.ManualRetry(t.Context(), "publication", "pub_old", false, time.Now()); err == nil {
			t.Errorf("%s: one press would send it again", is)
		}
	}
}

// A consent to pay ends with the restore: the copy does not know what was spent after it.
func TestRestoreEndsAConsentToPay(t *testing.T) {
	s := emptyFarm(t)
	now := time.Now().UTC()
	execSeed(t, s, `INSERT INTO brands(id,slug,name,niche,language,market_country,created_at,updated_at) VALUES('b','b','B','n','uk-UA','UA','t','t')`)
	execSeed(t, s, `INSERT INTO cloud_orders(id,brand_id,character,name,look,state,max_calls,max_micro,until_at,price_draw,price_edit,updated_at,created_at) VALUES('o','b','fox','Лис','look','BATCH',9,900000,?1,1000,1000,?2,?2)`,
		FormatTime(now.Add(20*time.Hour)), FormatTime(now))
	execSeed(t, s, `INSERT INTO cloud_calls(id,order_id,part,attempt,prompt,seed) VALUES('c1','o','body',1,'p',1),('c2','o','head',1,'p',2)`)
	ctx := t.Context()
	if err := s.CloudClaim(ctx, cloudart.Call{ID: "c1", Order: "o"}, 1000, now); err != nil {
		t.Fatal("the fixture cannot pay", err)
	}
	path := copyOf(t, s)
	execSeed(t, s, "UPDATE cloud_calls SET state='DONE' WHERE id='c1'")
	if _, err := s.RestoreFromSnapshot(ctx, path); err != nil {
		t.Fatal(err)
	}
	execSeed(t, s, "UPDATE cloud_calls SET state='DONE' WHERE id='c1'")
	execSeed(t, s, "UPDATE cloud_calls SET state='PLANNED' WHERE id='c2'")
	execSeed(t, s, "UPDATE cloud_orders SET state='BATCH'")
	if err := s.CloudClaim(ctx, cloudart.Call{ID: "c2", Order: "o"}, 1000, time.Now().UTC().Add(time.Second)); !errors.Is(err, cloudart.ErrTime) {
		t.Fatal("the old consent still pays", err)
	}
}

// The clock is read again by the row itself: the engine looked at it before a slow upload.
func TestAConsentIsOverWhenItsTimeIs(t *testing.T) {
	s := emptyFarm(t)
	now := time.Date(2027, 1, 5, 10, 0, 0, 0, time.UTC)
	execSeed(t, s, `INSERT INTO brands(id,slug,name,niche,language,market_country,created_at,updated_at) VALUES('b','b','B','n','uk-UA','UA','t','t')`)
	execSeed(t, s, `INSERT INTO cloud_orders(id,brand_id,character,name,look,state,max_calls,max_micro,until_at,price_draw,price_edit,updated_at,created_at) VALUES('o','b','fox','Лис','look','TRIAL',9,900000,?1,1000,1000,?1,?1)`, FormatTime(now))
	execSeed(t, s, `INSERT INTO cloud_calls(id,order_id,part,attempt,prompt,seed) VALUES('c1','o','body',1,'p',1)`)
	for _, late := range []time.Duration{0, time.Millisecond, time.Hour} {
		if err := s.CloudClaim(t.Context(), cloudart.Call{ID: "c1", Order: "o"}, 1000, now.Add(late)); !errors.Is(err, cloudart.ErrTime) {
			t.Error(late, err)
		}
	}
	if err := s.CloudClaim(t.Context(), cloudart.Call{ID: "c1", Order: "o"}, 1000, now.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
}

// The only other channel already has this video: the refusal is said in words, not by an index of the base.
func TestABannedPostDoesNotGoWhereTheVideoIs(t *testing.T) {
	f := guardedPost(t, "PUBLISHED")
	ts := FormatTime(decided)
	f.exec(`INSERT INTO platform_accounts(id,brand_id,platform,handle,execution_mode,account_status,created_at,updated_at) VALUES('ban',?1,'youtube','@ban','manual_outbox','BANNED',?2,?2)`, f.brand, ts)
	f.exec(`INSERT INTO publications(id,variant_id,account_id,platform,status,scheduled_at,created_at,updated_at) VALUES('q','v1','ban','youtube','FAILED',?1,?1,?1)`, ts)
	if _, err := f.ManualRetry(t.Context(), "publication", "q", false, decided); err == nil || !strings.Contains(err.Error(), "вільного каналу") {
		t.Fatal(err)
	}
}
