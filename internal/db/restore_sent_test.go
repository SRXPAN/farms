package db

import (
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

// postStates are read from the code itself: a state that is added later is tested without anybody remembering it.
func postStates(t *testing.T) (states []string) {
	t.Helper()
	code, err := os.ReadFile("../models/states.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range regexp.MustCompile(`PublicationStatus = "([A-Z_]+)"`).FindAllStringSubmatch(string(code), -1) {
		states = append(states, m[1])
	}
	if len(states) < 11 {
		t.Fatal(states)
	}
	return states
}

type postRow struct {
	status, reason, url string
	commit              int
}

func readPost(t *testing.T, s *Store, id string) (p postRow) {
	t.Helper()
	if err := s.Reader().QueryRow("SELECT status,commit_point_reached,coalesce(error_reason,''),coalesce(post_url,'') FROM publications WHERE id=?", id).
		Scan(&p.status, &p.commit, &p.reason, &p.url); err != nil {
		t.Fatal(id, err)
	}
	return p
}

// Whatever state a post had in the copy, what this computer knows about it is stronger. A post that is out stays out and
// cannot be sent again, a post that may be out waits for a person who is told why.
func TestRestoreNeverForgetsASentPost(t *testing.T) {
	const link = "https://www.youtube.com/shorts/abcdefghijk"
	for _, was := range postStates(t) {
		for _, is := range []string{"PUBLISHED", "DRAFT_UPLOADED", "PUBLISHING", "ACTION_REQUIRED", "NEEDS_HUMAN"} {
			ctx, s := t.Context(), emptyFarm(t)
			addPost(t, s, "pub_x", restoreVideo(t, s), was)
			execSeed(t, s, "UPDATE publications SET scheduled_at=?,error_reason='стара причина'", FormatTime(time.Now().Add(5*time.Hour)))
			path := copyOf(t, s)
			execSeed(t, s, "UPDATE publications SET status=?,commit_point_reached=1,post_url=?", is, link)
			if _, err := s.RestoreFromSnapshot(ctx, path); err != nil {
				t.Fatalf("%s/%s: %v", was, is, err)
			}
			got := readPost(t, s, "pub_x")
			if was == "SUPERSEDED" || was == "PUBLISHED" || was == "DRAFT_UPLOADED" && is != "PUBLISHED" {
				if got.status != was {
					t.Errorf("%s/%s: a finished post became %+v", was, is, got)
				}
				continue
			}
			if is == "PUBLISHED" || is == "DRAFT_UPLOADED" {
				if got.status != is || got.commit != 1 || got.url != link {
					t.Errorf("%s/%s: the farm forgot that the post is out: %+v", was, is, got)
				}
				if err := s.ResolvePublication(ctx, "pub_x", "retry", "", "", time.Now()); err == nil {
					t.Errorf("%s/%s: one press sends it again", was, is)
				}
			} else if got.status != "ACTION_REQUIRED" || got.commit != 1 || !strings.Contains(got.reason, "з копії") {
				t.Errorf("%s/%s: nobody is told to look at the channel: %+v", was, is, got)
			}
			if _, err := s.ManualRetry(ctx, "publication", "pub_x", false, time.Now()); err == nil {
				t.Errorf("%s/%s: an ordinary repeat sends it again", was, is)
			}
		}
	}
}

// The post was stopped before the last click both in the copy and now. Nothing has gone out, so nothing changes.
func TestRestoreLeavesAStoppedPostAlone(t *testing.T) {
	ctx, s := t.Context(), emptyFarm(t)
	addPost(t, s, "pub_x", restoreVideo(t, s), "ACTION_REQUIRED")
	execSeed(t, s, "UPDATE publications SET error_code='AUTH_EXPIRED',error_reason='вхід'")
	held, err := s.RestoreFromSnapshot(ctx, copyOf(t, s))
	if got := readPost(t, s, "pub_x"); err != nil || held.Posts != 0 || got.commit != 0 || got.reason != "вхід" {
		t.Fatal(held, got, err)
	}
}

// After a loss of the disk every state that one press sends again asks a person first.
func TestRestoreOnANewDiskAsksAboutEveryStoppedPost(t *testing.T) {
	for _, was := range []string{"FAILED", "QUARANTINE", "ACTION_REQUIRED", "NEEDS_HUMAN", "PUBLISHING"} {
		s := emptyFarm(t)
		addPost(t, s, "pub_x", restoreVideo(t, s), was)
		fresh := emptyFarm(t)
		held, err := fresh.RestoreFromSnapshot(t.Context(), copyOf(t, s))
		if got := readPost(t, fresh, "pub_x"); err != nil || held.Posts != 1 || got.status != "ACTION_REQUIRED" || got.commit != 1 || !strings.Contains(got.reason, "з копії") {
			t.Errorf("%s: %+v %+v %v", was, held, got, err)
		}
	}
}

// The plan was made anew after the copy: another record of the same video in the same channel went out.
func TestRestoreKeepsTheRecordThatWentOut(t *testing.T) {
	for _, was := range []string{"FAILED", "CANCELLED", "SCHEDULED", "ACTION_REQUIRED"} {
		ctx, s := t.Context(), emptyFarm(t)
		v := restoreVideo(t, s)
		addPost(t, s, "pub_old", v, was)
		execSeed(t, s, "UPDATE publications SET scheduled_at=?", FormatTime(time.Now().Add(5*time.Hour)))
		path := copyOf(t, s)
		execSeed(t, s, "UPDATE publications SET status='SUPERSEDED'")
		addPost(t, s, "pub_new", v, "PUBLISHED")
		execSeed(t, s, "UPDATE publications SET commit_point_reached=1 WHERE id='pub_new'")
		if _, err := s.RestoreFromSnapshot(ctx, path); err != nil {
			t.Fatal(was, err)
		}
		if before, after := readPost(t, s, "pub_old"), readPost(t, s, "pub_new"); before.status != "SUPERSEDED" || after.status != "PUBLISHED" {
			t.Errorf("%s: %+v %+v", was, before, after)
		}
	}
}

// The queue of a copy never starts by itself: the switch goes off in the same transaction that brings the queue.
func TestRestoreSwitchesTheAutopilotOff(t *testing.T) {
	ctx, s := t.Context(), emptyFarm(t)
	if err := s.SetRuntimeState(ctx, "autopilot_enabled", "true", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RestoreFromSnapshot(ctx, copyOf(t, s)); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{"autopilot_enabled": "false", RestoredQueue: "true"} {
		if got, ok, err := s.GetRuntimeState(ctx, key); err != nil || !ok || got != want {
			t.Errorf("%s: %q %v %v", key, got, ok, err)
		}
	}
}
