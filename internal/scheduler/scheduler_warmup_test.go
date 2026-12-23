package scheduler

import (
	"context"
	"errors"
	"testing"
	"time"
	_ "time/tzdata"

	"farms/internal/db"
)

func TestWarmupReadinessWindowAndDurableDay(t *testing.T) {
	ctx := context.Background()
	_, s := openTestStore(t, false)
	now := time.Date(2026, 12, 22, 13, 59, 0, 0, time.UTC) // 08:59 in New York
	for _, row := range []struct {
		id, region, last string
		confirmed        bool
	}{
		{"us", "US", "", true}, {"unconfirmed", "US", "", false}, {"inactive", "PL", "", true},
		{"already_done", "DE", db.FormatTime(now.Add(-time.Hour)), true},
	} {
		_, err := s.Writer().ExecContext(ctx, `INSERT INTO android_devices(id,serial,status,onboarding_stage,geo_tag,manual_login_confirmed,last_warmup_at,created_at,updated_at,onboarding_managed)
 VALUES(?1,?1,'ONLINE','warming_up',?2,?3,?4,?5,?5,1)`, row.id, row.region, row.confirmed, row.last, db.FormatTime(now))
		if err != nil {
			t.Fatal(err)
		}
	}
	failure := errors.New("probe failed")
	attempts := 0
	tick := func() error {
		return runWarmup(ctx, s, func() time.Time { return now }, func(_ context.Context, id string) error {
			if id != "us" {
				t.Fatalf("unexpected probe %s", id)
			}
			attempts++
			return failure
		})
	}
	if err := tick(); err != nil || attempts != 0 {
		t.Fatal(err, attempts)
	}
	now = now.Add(time.Minute)
	if err := tick(); !errors.Is(err, failure) || attempts != 1 {
		t.Fatal(err, attempts)
	}
	if err := tick(); err != nil || attempts != 1 {
		t.Fatal(err, attempts)
	}
	now = now.Add(10 * time.Hour) // 19:00 local
	if _, err := s.Writer().Exec("DELETE FROM runtime_state WHERE key='warmup_attempt:us'"); err != nil {
		t.Fatal(err)
	}
	if err := tick(); err != nil || attempts != 1 {
		t.Fatal(err, attempts)
	}
	now = now.Add(14 * time.Hour)
	if _, err := s.Writer().Exec("UPDATE android_devices SET status='OFFLINE' WHERE id='already_done'"); err != nil {
		t.Fatal(err)
	}
	if err := tick(); !errors.Is(err, failure) || attempts != 2 {
		t.Fatal(err, attempts)
	}
}
