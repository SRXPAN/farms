package db

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"farms/migrations"
)

func emptyFarm(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if err := s.MigrateFS(t.Context(), migrations.FS); err != nil {
		t.Fatal(err)
	}
	return s
}

func copyOf(t *testing.T, s *Store) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "copy.db")
	if _, err := s.Writer().ExecContext(t.Context(), "VACUUM INTO ?", path); err != nil {
		t.Fatal(err)
	}
	return path
}

// ask books tokens for one request to a paid model and writes its price when it is known.
func ask(t *testing.T, s *Store, now time.Time, job string, tokens int64, micro *int64) {
	t.Helper()
	id, err := s.ReserveTokens(t.Context(), now, job, tokens, 1_000_000, 1_000_000)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RecordUsage(t.Context(), Usage{Reservation: id, BilledTokens: &tokens, Job: job, Model: "paid", Micro: micro, Success: true, At: now}); err != nil {
		t.Fatal(err)
	}
}

func price(v int64) *int64 { return &v }

// The limit of the paid model does not fill up again after a restore, however often it is repeated.
func TestRestoreKeepsTheUseOfThePaidModel(t *testing.T) {
	ctx, s := t.Context(), emptyFarm(t)
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	ask(t, s, now, "a", 100, price(1_000_000))
	booked, err := s.ReserveTokens(ctx, now, "open", 50, 1_000_000, 1_000_000)
	if err != nil {
		t.Fatal(err)
	}
	path := copyOf(t, s)
	fifty := int64(70)
	if err := s.RecordUsage(ctx, Usage{Reservation: booked, BilledTokens: &fifty, Job: "open", Model: "paid", Micro: price(500_000), Success: true, At: now}); err != nil {
		t.Fatal(err)
	}
	ask(t, s, now.Add(time.Minute), "b", 1000, price(3_000_000))
	if _, err := s.ReserveTokens(ctx, now, "running", 30, 1_000_000, 1_000_000); err != nil {
		t.Fatal(err)
	}
	want, err := s.Spent(ctx, now)
	if err != nil || want.Day != 1200 || want.Month != 4_500_000 {
		t.Fatal(want, err)
	}
	for range 2 {
		held, err := s.RestoreFromSnapshot(ctx, path)
		if err != nil || held.Budget {
			t.Fatal(held, err)
		}
		if got, err := s.Spent(ctx, now); err != nil || got != want {
			t.Fatalf("%+v, want %+v %v", got, want, err)
		}
	}
	if err := s.CheckBudget(ctx, now, 4_500_000); !errors.Is(err, ErrMonthlyCap) {
		t.Fatal(err)
	}
	var loose int
	if err := s.Reader().QueryRow(`SELECT count(*) FROM llm_usage u WHERE NOT EXISTS(SELECT 1 FROM usage_share WHERE usage_id=u.id)`).Scan(&loose); err != nil || loose != 0 {
		t.Fatal(loose, err)
	}
}

// On a new computer nobody knows what was spent after the copy. The paid model waits for the sum from the owner.
func TestRestoreOnANewDiskAsksForTheSpentSum(t *testing.T) {
	ctx, old, fresh := t.Context(), emptyFarm(t), emptyFarm(t)
	now := time.Now().UTC()
	ask(t, old, now, "a", 100, price(1_000_000))
	path := copyOf(t, old)
	ask(t, fresh, now.Add(time.Second), "x", 10, price(200_000)) // its numbers are taken in the copy
	held, err := fresh.RestoreFromSnapshot(ctx, path)
	if err != nil || !held.Budget {
		t.Fatal(held, err)
	}
	got, err := fresh.Spent(ctx, now)
	if err != nil || got.Day != 110 || got.Month != 1_200_000 || got.Unknown != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	if err := fresh.CheckBudget(ctx, now, 9_000_000); !errors.Is(err, ErrUnknownCost) {
		t.Fatal(err)
	}
	if held, err = fresh.RestoreFromSnapshot(ctx, path); err != nil || held.Budget {
		t.Fatal("asked twice", held, err)
	}
	var id int64
	if err := fresh.Reader().QueryRow("SELECT id FROM llm_usage WHERE cost_micro IS NULL").Scan(&id); err != nil {
		t.Fatal(err)
	}
	if err := fresh.SettleUsage(ctx, id, 300_000); err != nil {
		t.Fatal(err)
	}
	if err := fresh.CheckBudget(ctx, now, 9_000_000); err != nil {
		t.Fatal(err)
	}
	// A farm that has never paid for a model is not asked for anything.
	free := emptyFarm(t)
	if held, err := free.RestoreFromSnapshot(ctx, copyOf(t, free)); err != nil || held != (Restored{}) {
		t.Fatal(held, err)
	}
}

// The video was planned and published after the copy. Its post stays known, so the channel does not get it again.
func TestRestoreKeepsPostsTheCopyDoesNotKnow(t *testing.T) {
	ctx, s, now := t.Context(), emptyFarm(t), time.Now()
	if _, err := s.CreateBrand(ctx, Brand{ID: "br_a", Slug: "a", Name: "A", Niche: "x", Language: "en-US", MarketCountry: "US", Status: "ACTIVE"}, now); err != nil {
		t.Fatal(err)
	}
	seedDelivery(t, s, "br_a")
	topic, err := s.CreateTopic(ctx, "br_a", "Queue", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	videos := []string{}
	for range 3 {
		v, err := s.CreateTopicVideo(ctx, topic, "Hook", storyJSON, now)
		if err != nil {
			t.Fatal(err)
		}
		videos = append(videos, v.ID)
	}
	path := copyOf(t, s)
	addPost(t, s, "pub_out", videos[0], "PUBLISHED")
	addPost(t, s, "pub_sending", videos[1], "PUBLISHING")
	addPost(t, s, "pub_waiting", videos[2], "SCHEDULED")
	for range 2 {
		if _, err := s.RestoreFromSnapshot(ctx, path); err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		rows, err := s.Reader().Query("SELECT id,status FROM publications")
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var id, status string
			if err := rows.Scan(&id, &status); err != nil {
				t.Fatal(err)
			}
			got[id] = status
		}
		_ = rows.Close()
		if len(got) != 2 || got["pub_out"] != "PUBLISHED" || got["pub_sending"] != "ACTION_REQUIRED" {
			t.Fatal(got)
		}
	}
}
