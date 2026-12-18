package orchestrator

import (
	"strings"
	"testing"
	"time"
)

// mask opens the given hours on the given weekdays (0 = Monday).
func mask(days []int, hours ...int) string {
	b := []byte(strings.Repeat("0", 168))
	for _, d := range days {
		for _, h := range hours {
			b[d*24+h] = '1'
		}
	}
	return string(b)
}

func TestWeekHoursPlaceSlotsOnlyInOpenHours(t *testing.T) {
	loc, _ := time.LoadLocation("Europe/Kyiv")
	// Wednesday 2026-12-09 10:00 Kyiv. Open: Mon-Fri 18h and 19h only.
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, loc)
	in := ScheduleInput{Now: now, TargetTimezone: "Europe/Kyiv", MaxPostsPerDay: 2, JitterMin: -15, JitterMax: 25,
		WeekHours: mask([]int{0, 1, 2, 3, 4}, 18, 19), ExistingDayCounts: map[string]int{}}
	jitter := func(int, int) int { return 25 }
	for used, wantHour := range []int{18, 19} {
		in.ExistingDayCounts["2026-12-09"] = used
		got, err := ComputeScheduleSlot(in, jitter)
		if err != nil {
			t.Fatal(err)
		}
		local := got.In(loc)
		if local.Format("2006-01-02") != "2026-12-09" || local.Hour() != wantHour {
			t.Fatalf("slot %d landed at %s, want hour %d", used, local, wantHour)
		}
	}
	// A full Friday skips the closed weekend.
	in.Now = time.Date(2026, 12, 11, 20, 30, 0, 0, loc)
	in.ExistingDayCounts = map[string]int{}
	got, err := ComputeScheduleSlot(in, jitter)
	if err != nil {
		t.Fatal(err)
	}
	if local := got.In(loc); local.Weekday() != time.Monday || local.Hour() != 18 {
		t.Fatalf("after Friday's last open hour the next slot must be Monday 18h, got %s", local)
	}
}

func TestWeekHoursTodayStartsAfterNow(t *testing.T) {
	loc := time.UTC
	now := time.Date(2026, 12, 9, 18, 40, 0, 0, loc) // Wednesday
	in := ScheduleInput{Now: now, TargetTimezone: "UTC", MaxPostsPerDay: 1, WeekHours: mask([]int{2}, 9, 18, 19)}
	got, err := ComputeScheduleSlot(in, func(int, int) int { return 0 })
	if err != nil {
		t.Fatal(err)
	}
	if !got.After(now) || got.Hour() < 18 || got.Day() != 9 {
		t.Fatalf("today's slot must be in a later open hour, got %s", got)
	}
}
