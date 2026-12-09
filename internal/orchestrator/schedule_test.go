package orchestrator

import (
	"testing"
	"time"
)

func TestComputeScheduleSlotDripFeedAndJitter(t *testing.T) {
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)

	// 5 active brands from one source with MaxBrandsPerDay=2 -> spreads across day 0, 0, 1, 1, 2.
	var dates []string
	for brandIdx := 0; brandIdx < 5; brandIdx++ {
		ts, err := ComputeScheduleSlot(ScheduleInput{
			Now:             now,
			TargetTimezone:  "America/New_York",
			WindowStart:     "09:00",
			WindowEnd:       "21:00",
			MaxPostsPerDay:  2,
			BrandOrderIndex: brandIdx,
			MaxBrandsPerDay: 2,
			JitterMin:       -15,
			JitterMax:       25,
		}, func(minMin, maxMin int) int { return 10 })
		if err != nil {
			t.Fatalf("brand %d ComputeScheduleSlot failed: %v", brandIdx, err)
		}
		loc, _ := time.LoadLocation("America/New_York")
		dates = append(dates, ts.In(loc).Format("2006-01-02"))
	}

	if dates[0] != "2026-12-09" || dates[1] != "2026-12-09" ||
		dates[2] != "2026-12-10" || dates[3] != "2026-12-10" ||
		dates[4] != "2026-12-11" {
		t.Fatalf("unexpected Drip-Feed spread across days: %v", dates)
	}

	// Daily limit already full on day 0 -> rolls to day 1; inter-platform gap shifts 25m.
	p0, err := ComputeScheduleSlot(ScheduleInput{
		Now:                now,
		TargetTimezone:     "Europe/Kyiv",
		WindowStart:        "09:00",
		WindowEnd:          "21:00",
		MaxPostsPerDay:     2,
		PlatformOrderIndex: 0,
		JitterMin:          -15,
		JitterMax:          25,
		ExistingDayCounts:  map[string]int{"2026-12-09": 2},
	}, func(_, _ int) int { return 0 })
	if err != nil {
		t.Fatal(err)
	}
	p1, err := ComputeScheduleSlot(ScheduleInput{
		Now:                now,
		TargetTimezone:     "Europe/Kyiv",
		WindowStart:        "09:00",
		WindowEnd:          "21:00",
		MaxPostsPerDay:     2,
		PlatformOrderIndex: 1,
		JitterMin:          -15,
		JitterMax:          25,
		ExistingDayCounts:  map[string]int{"2026-12-09": 2},
	}, func(_, _ int) int { return 0 })
	if err != nil {
		t.Fatal(err)
	}

	kyiv, _ := time.LoadLocation("Europe/Kyiv")
	if p0.In(kyiv).Format("2006-01-02") != "2026-12-10" {
		t.Errorf("expected rollover to 2026-12-10, got %s", p0.In(kyiv))
	}
	if diff := p1.Sub(p0); diff != 25*time.Minute {
		t.Errorf("expected 25m inter-platform stagger, got %v", diff)
	}
}
