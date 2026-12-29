package db

import (
	"testing"
	"time"
)

func restoreVideo(t *testing.T, s *Store) string {
	t.Helper()
	ctx, now := t.Context(), time.Now()
	if _, err := s.CreateBrand(ctx, Brand{ID: "br_a", Slug: "a", Name: "A", Niche: "x", Language: "en-US", MarketCountry: "US", Status: "ACTIVE"}, now); err != nil {
		t.Fatal(err)
	}
	seedDelivery(t, s, "br_a")
	topic, err := s.CreateTopic(ctx, "br_a", "Queue", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.CreateTopicVideo(ctx, topic, "Hook", storyJSON, now)
	if err != nil {
		t.Fatal(err)
	}
	return v.ID
}

// The copy holds a post at rest, the author repeated it later and it went out. One press must not send it again.
func TestRestoreHoldsARepeatedPost(t *testing.T) {
	for _, was := range []string{"SCHEDULED", "FAILED", "QUARANTINE", "NEEDS_HUMAN", "EXPORTED", "CANCELLED", "ACTION_REQUIRED"} {
		for _, is := range []string{"PUBLISHED", "PUBLISHING", "DRAFT_UPLOADED", ""} { // empty: the disk is lost
			ctx, s := t.Context(), emptyFarm(t)
			v := restoreVideo(t, s)
			addPost(t, s, "pub_x", v, was)
			execSeed(t, s, "UPDATE publications SET scheduled_at=?", FormatTime(time.Now().Add(5*time.Hour)))
			path := copyOf(t, s)
			if is == "" {
				if s = emptyFarm(t); was == "SCHEDULED" || was == "EXPORTED" || was == "CANCELLED" {
					continue // planned for later or taken out by a person: nothing says that it has gone out
				}
			} else {
				execSeed(t, s, "UPDATE publications SET status=?,commit_point_reached=1", is)
			}
			held, err := s.RestoreFromSnapshot(ctx, path)
			want := 1
			if is == "PUBLISHED" || is == "DRAFT_UPLOADED" {
				want = 0 // known to be out: nothing to look for
			}
			if err != nil || held.Posts != want {
				t.Fatalf("%s/%s: %+v %v", was, is, held, err)
			}
			if _, err := s.ManualRetry(ctx, "publication", "pub_x", false, time.Now()); err == nil {
				t.Errorf("%s/%s: an ordinary repeat sends it again", was, is)
			}
		}
	}
}

// After a loss of the disk a package whose time has passed may have been uploaded by hand; a later one has not.
func TestRestoreAsksAboutAnOldPackage(t *testing.T) {
	for hours, want := range map[int]int{-5: 1, 5: 0} {
		s := emptyFarm(t)
		addPost(t, s, "pub_x", restoreVideo(t, s), "EXPORTED")
		execSeed(t, s, "UPDATE publications SET scheduled_at=?", FormatTime(time.Now().Add(time.Duration(hours)*time.Hour)))
		if held, err := emptyFarm(t).RestoreFromSnapshot(t.Context(), copyOf(t, s)); err != nil || held.Posts != want {
			t.Errorf("%d h: %+v %v", hours, held, err)
		}
	}
}

// What the copy has no place for is counted, so a person can be told.
func TestRestoreTellsWhatIsNewerThanTheCopy(t *testing.T) {
	ctx, s := t.Context(), emptyFarm(t)
	path := copyOf(t, s)
	addPost(t, s, "pub_new", restoreVideo(t, s), "PUBLISHED")
	if held, err := s.RestoreFromSnapshot(ctx, path); err != nil || held.Gone != 1 {
		t.Fatalf("%+v %v", held, err)
	}
}

// Two computers have used the same numbers for different requests: neither use may disappear.
func TestRestoreAddsTheUseOfTwoComputers(t *testing.T) {
	ctx, old, fresh, now := t.Context(), emptyFarm(t), emptyFarm(t), time.Now().UTC()
	ask(t, old, now, "j", 100, price(1_000_000))
	a := copyOf(t, old)
	ask(t, old, now.Add(time.Second), "same", 7, price(10_000))
	b := copyOf(t, old)
	if _, err := fresh.RestoreFromSnapshot(ctx, a); err != nil {
		t.Fatal(err)
	}
	ask(t, fresh, now.Add(2*time.Second), "same", 5000, price(2_000_000))
	for _, path := range []string{b, a, b} {
		if _, err := fresh.RestoreFromSnapshot(ctx, path); err != nil {
			t.Fatal(err)
		}
		if got, err := fresh.Spent(ctx, now); err != nil || got.Day != 5107 || got.Month != 3_010_000 {
			t.Fatalf("%+v %v", got, err)
		}
	}
}
