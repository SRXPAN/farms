package pipeline

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
	"unicode"

	"farms/internal/db"
)

// A crash in the middle of a montage loses nothing: the next pass takes the same shots and the same voice,
// and nobody pays for another text or another search.
func TestCrashKeepsTheChosenShots(t *testing.T) {
	ctx := context.Background()
	f := textFarm(t, newWriterMock())
	f.library(t, bridges(14)...)
	id := f.held(t)
	if err := f.approve(t, id); err != nil {
		t.Fatal(err)
	}
	_, before := f.board(t, id)
	calls := len(f.prompts)
	old := db.FormatTime(regressNow.Add(-2 * time.Hour))
	if _, err := f.Store.Writer().Exec(`UPDATE variants SET status='RENDERING',worker_boot_id='dead',locked_at=?,updated_at=?,video_path=NULL WHERE id=?`, old, old, id); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Store.RecoverStuckJobs(ctx, "boot", regressNow, 30*time.Minute); err != nil {
		t.Fatal(err)
	}
	if v, _ := f.board(t, id); v.Status != "MUTATED" {
		t.Fatal(v.Status)
	}
	if _, err := f.renderOne(ctx, "boot", id); err != nil {
		t.Fatal(err)
	}
	v, after := f.board(t, id)
	voice, err := os.ReadFile(filepath.Join(f.Root, "temp", db.TopicSourceID(f.topic.ID), id, "tts.calls"))
	if v.Status == "MUTATED" || fmt.Sprint(before.ShotIDs) != fmt.Sprint(after.ShotIDs) || len(f.prompts) != calls || len(f.searches(t)) != 0 || err != nil || string(voice) != "." {
		t.Fatal(v.Status, before.ShotIDs, after.ShotIDs, len(f.prompts)-calls, string(voice), err)
	}
}

// A cancelled or a dead search decides nothing: the approved text waits and the choices are not touched.
func TestInterruptedSearchDecidesNothing(t *testing.T) {
	f := textFarm(t, newWriterMock())
	f.library(t, bridges(1)...)
	id := f.held(t)
	v, _ := f.board(t, id)
	cancelled, stop := context.WithCancel(context.Background())
	stop()
	if _, err := f.findShots(cancelled, id, StoryRevision(v), 1); err == nil {
		t.Fatal("a cancelled search has an answer")
	}
	t.Setenv("PIPE_SCOUT_DOWN", "1")
	if _, err := f.findShots(context.Background(), id, StoryRevision(v), 1); !errors.Is(err, errScoutDown) {
		t.Fatal(err)
	}
	if after, _ := f.board(t, id); after.ScriptJSON != v.ScriptJSON || after.UpdatedAt != v.UpdatedAt {
		t.Fatal("an interrupted search changed the video")
	}
}

// Two hands on one scene: exactly one of them wins, the other learns that the script has changed.
func TestTwoChoicesAtOnce(t *testing.T) {
	f := textFarm(t, newWriterMock())
	ids := f.library(t, append(bridges(14), clip{name: "x", ms: 9000, tags: []string{"bridge"}}, clip{name: "y", ms: 9000, tags: []string{"bridge"}})...)
	id := f.held(t)
	v, _ := f.board(t, id)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, name := range []string{"x", "y"} {
		wg.Go(func() {
			errs[i] = PickShot(context.Background(), f.Store, f.Root, id, StoryRevision(v), 1, ids[name], false, regressNow.Add(time.Duration(i+1)*time.Second))
		})
	}
	wg.Wait()
	won := 0
	for i, err := range errs {
		if err == nil {
			won++
			if _, sb := f.board(t, id); sb.Scenes[0].Pick.Shot != ids[[]string{"x", "y"}[i]] {
				t.Fatal("the winner is not saved")
			}
		} else if !errors.Is(err, ErrScriptChanged) {
			t.Fatal(err)
		}
	}
	if won != 1 {
		t.Fatal(errs)
	}
}

// The voice may speak any language: the idea of a shot is English, like the tags and the picture model.
func TestUkrainianVoiceEnglishIdeas(t *testing.T) {
	ctx := context.Background()
	f := textFarm(t, newWriterMock())
	ids := f.library(t, clip{name: "bridge", ms: 9000, tags: []string{"bridge", "river"}})
	t.Setenv("PIPE_SCOUT_EMPTY", "1")
	sb := topicStoryboard{TopicID: f.topic.ID, Genre: "facts", Scenes: []storyScene{
		{Visual: "old bridge", Sec: 3, Narration: "Цей міст стоїть над річкою вже сто років."},
		{Visual: "closed ticket office", Sec: 3, Narration: "Каса зачинена з минулого тижня."}}}
	c, err := newCasting(ctx, f.Engine, "", "brand_en", &sb)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.run(ctx); err != nil {
		t.Fatal(err)
	}
	if sb.Scenes[0].Pick.Shot != ids["bridge"] || sb.Scenes[1].Pick.State != sceneMissing {
		t.Fatalf("%+v %+v", sb.Scenes[0].Pick, sb.Scenes[1].Pick)
	}
	for _, p := range f.searches(t) {
		for _, r := range fmt.Sprint(p["targets"]) {
			if unicode.Is(unicode.Cyrillic, r) {
				t.Fatal(p["targets"])
			}
		}
	}
}

// The first choice of an author wins over the automatic match, whatever scene it would have gone to.
func TestFirstChoiceBeatsTheMatch(t *testing.T) {
	ctx := context.Background()
	f := textFarm(t, newWriterMock())
	ids := f.library(t, bridges(8)...)
	id := f.held(t)
	for name, shot := range ids {
		if _, err := f.Store.Writer().Exec("UPDATE variants SET script_json=json_remove(script_json,'$.shot_ids','$.scenes[0].pick','$.scenes[1].pick','$.scenes[2].pick','$.scenes[3].pick','$.scenes[4].pick','$.scenes[5].pick') WHERE id=?", id); err != nil {
			t.Fatal(err)
		}
		v, before := f.board(t, id)
		if before.directed() {
			t.Fatal("the text is not bare")
		}
		if err := PickShot(ctx, f.Store, f.Root, id, StoryRevision(v), 4, shot, true, regressNow.Add(time.Minute)); err != nil {
			t.Fatal(name, err)
		}
		if _, sb := f.board(t, id); sb.Scenes[3].Pick.Shot != shot || sb.Scenes[3].Pick.By != byAuthor || sb.Scenes[3].Pick.Label != "" || sb.Scenes[0].Pick.Shot == shot {
			t.Fatalf("%s %+v", name, sb.Scenes[3].Pick)
		}
	}
}
