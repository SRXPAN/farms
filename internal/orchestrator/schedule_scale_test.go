package orchestrator

import (
	"fmt"
	"testing"
	"time"
)

func assertSlotInWindow(t *testing.T, label string, slotUTC, nowUTC time.Time, tz, winStartStr, winEndStr string) time.Time {
	t.Helper()
	loc, err := time.LoadLocation(tz)
	if err != nil {
		t.Fatalf("%s: load tz %s: %v", label, tz, err)
	}
	if !slotUTC.After(nowUTC) {
		t.Fatalf("%s: slot %s must be strictly after now %s", label, slotUTC, nowUTC)
	}
	localSlot := slotUTC.In(loc)
	day := time.Date(localSlot.Year(), localSlot.Month(), localSlot.Day(), 0, 0, 0, 0, loc)
	sh, sm, err := parseHHMM(winStartStr, 9, 0)
	if err != nil {
		t.Fatal(err)
	}
	eh, em, err := parseHHMM(winEndStr, 21, 0)
	if err != nil {
		t.Fatal(err)
	}
	winStart := time.Date(day.Year(), day.Month(), day.Day(), sh, sm, 0, 0, loc)
	winEnd := time.Date(day.Year(), day.Month(), day.Day(), eh, em, 0, 0, loc)
	if localSlot.Before(winStart) || !localSlot.Before(winEnd) {
		t.Fatalf("%s: slot %s outside [%s, %s) in %s", label, localSlot.Format(time.RFC3339), winStart.Format("15:04"), winEnd.Format("15:04"), tz)
	}
	return localSlot
}

func TestComputeScheduleSlotScale24AccountsAndBoundaries(t *testing.T) {
	zones := []string{"America/New_York", "Europe/Kyiv", "Asia/Tokyo", "UTC"}
	windows := [][2]string{{"09:00", "09:30"}, {"12:00", "12:30"}, {"22:30", "23:00"}}
	jitters := []int{-30, 0, 45}

	// 24 accounts across 4 brands x 6 platform slots, narrow 30-min windows, extreme jitter, late evening, and MinGapDays=2.
	nowList := []time.Time{
		time.Date(2026, 12, 17, 13, 0, 0, 0, time.UTC),  // daytime across TZ
		time.Date(2026, 12, 17, 22, 40, 0, 0, time.UTC), // late evening inside/past narrow windows
		time.Date(2026, 3, 8, 6, 0, 0, 0, time.UTC),     // US DST spring-forward day
		time.Date(2026, 11, 1, 5, 0, 0, 0, time.UTC),    // US DST fall-back day
	}

	for nIdx, now := range nowList {
		for acc := 0; acc < 24; acc++ {
			tz := zones[acc%len(zones)]
			win := windows[acc%len(windows)]
			jit := jitters[(acc+nIdx)%len(jitters)]
			minGap := 1
			var counts map[string]int
			if acc%3 == 0 {
				minGap = 2
				loc, _ := time.LoadLocation(tz)
				today := now.In(loc).Format("2006-01-02")
				tomorrow := now.In(loc).AddDate(0, 0, 1).Format("2006-01-02")
				counts = map[string]int{today: 1, tomorrow: 0}
			}

			in := ScheduleInput{
				Now:                now,
				TargetTimezone:     tz,
				WindowStart:        win[0],
				WindowEnd:          win[1],
				MaxPostsPerDay:     2,
				BrandOrderIndex:    acc / 6,
				PlatformOrderIndex: acc % 6, // up to +125m stagger vs 30m window
				MaxBrandsPerDay:    2,
				JitterMin:          -30,
				JitterMax:          45,
				MinGapDays:         minGap,
				ExistingDayCounts:  counts,
			}
			slot, err := ComputeScheduleSlot(in, func(_, _ int) int { return jit })
			if err != nil {
				t.Fatalf("nowIdx=%d acc=%d: ComputeScheduleSlot failed: %v", nIdx, acc, err)
			}
			label := fmt.Sprintf("nowIdx=%d acc=%d jit=%d", nIdx, acc, jit)
			localSlot := assertSlotInWindow(t, label, slot, now, tz, win[0], win[1])

			if minGap == 2 && counts != nil {
				slotDate := time.Date(localSlot.Year(), localSlot.Month(), localSlot.Day(), 0, 0, 0, 0, time.UTC)
				for dk, c := range counts {
					if c <= 0 {
						continue
					}
					posted, _ := time.Parse("2006-01-02", dk)
					diff := slotDate.Sub(posted)
					if diff < 0 {
						diff = -diff
					}
					if diff < 2*24*time.Hour {
						t.Fatalf("%s: MinGapDays=2 violated (slot=%s posted=%s)", label, localSlot.Format("2006-01-02"), dk)
					}
				}
			}
		}
	}
}

func TestComputeScheduleSlotDayZeroInsideWindowClamping(t *testing.T) {
	loc, _ := time.LoadLocation("Europe/Kyiv")
	// localNow = 22:55 inside narrow [22:30, 23:00): negative jitter (-30) clamps to winStart (< localNow),
	// so d==0 must advance into (localNow, winEnd) and clamp cleanly inside [22:30, 23:00).
	nowInside := time.Date(2026, 12, 17, 22, 55, 0, 0, loc).UTC()
	slot, err := ComputeScheduleSlot(ScheduleInput{
		Now:                nowInside,
		TargetTimezone:     "Europe/Kyiv",
		WindowStart:        "22:30",
		WindowEnd:          "23:00",
		MaxPostsPerDay:     1,
		PlatformOrderIndex: 2,
		JitterMin:          -30,
		JitterMax:          45,
	}, func(_, _ int) int { return -30 })
	if err != nil {
		t.Fatal(err)
	}
	localSlot := assertSlotInWindow(t, "inside-window-clamp", slot, nowInside, "Europe/Kyiv", "22:30", "23:00")
	if localSlot.Format("2006-01-02") != "2026-12-17" {
		t.Fatalf("expected same-day slot at 22:59, got %s", localSlot)
	}

	// localNow = 22:59:30 (<1m left before winEnd 23:00): must roll to next day [22:30, 23:00).
	nowTail := time.Date(2026, 12, 17, 22, 59, 30, 0, loc).UTC()
	rolled, err := ComputeScheduleSlot(ScheduleInput{
		Now:            nowTail,
		TargetTimezone: "Europe/Kyiv",
		WindowStart:    "22:30",
		WindowEnd:      "23:00",
		MaxPostsPerDay: 1,
		JitterMin:      -30,
		JitterMax:      45,
	}, func(_, _ int) int { return -30 })
	if err != nil {
		t.Fatal(err)
	}
	localRolled := assertSlotInWindow(t, "tail-rollover", rolled, nowTail, "Europe/Kyiv", "22:30", "23:00")
	if localRolled.Format("2006-01-02") != "2026-12-18" {
		t.Fatalf("expected rollover to 2026-12-18, got %s", localRolled)
	}
}
