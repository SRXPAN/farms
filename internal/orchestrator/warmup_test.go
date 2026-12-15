package orchestrator

import (
	"testing"
	"time"
)

func TestEffectiveWarmupRampAndGraduation(t *testing.T) {
	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	started := base.Format(time.RFC3339)

	// Day 0..1 of 4-day warmup: 1 post per 2 days.
	p0 := EffectiveWarmup("WARMING_UP", &started, 4, 3, base.Add(12*time.Hour))
	if !p0.Allowed || p0.MaxPerDay != 1 || p0.MinGapDays != 2 || p0.ShouldGraduate {
		t.Fatalf("phase 1 unexpected: %+v", p0)
	}
	// Day 2..3 of 4-day warmup: 1 post per day.
	p1 := EffectiveWarmup("WARMING_UP", &started, 4, 3, base.Add(48*time.Hour))
	if !p1.Allowed || p1.MaxPerDay != 1 || p1.MinGapDays != 1 || p1.ShouldGraduate {
		t.Fatalf("phase 2 unexpected: %+v", p1)
	}
	// Day 4+: graduate to target limit.
	p2 := EffectiveWarmup("WARMING_UP", &started, 4, 3, base.Add(96*time.Hour))
	if !p2.Allowed || p2.MaxPerDay != 3 || p2.MinGapDays != 1 || !p2.ShouldGraduate {
		t.Fatalf("graduation unexpected: %+v", p2)
	}
	// BANNED / COOLDOWN blocked.
	if p := EffectiveWarmup("COOLDOWN", &started, 4, 3, base); p.Allowed {
		t.Fatalf("COOLDOWN must not be allowed: %+v", p)
	}
}

func TestComputeScheduleSlotNeverOverflowsWindowAndRespectsMinGap(t *testing.T) {
	now := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	// Narrow 1h window + large platform stagger + max jitter must still stay strictly inside [09:00, 10:00).
	ts, err := ComputeScheduleSlot(ScheduleInput{
		Now:                now,
		TargetTimezone:     "UTC",
		WindowStart:        "09:00",
		WindowEnd:          "10:00",
		MaxPostsPerDay:     1,
		PlatformOrderIndex: 3, // +75m stagger
		JitterMin:          0,
		JitterMax:          25,
	}, func(_, maxMin int) int { return maxMin })
	if err != nil {
		t.Fatal(err)
	}
	clock := ts.UTC().Format("15:04")
	if clock < "09:00" || clock >= "10:00" {
		t.Fatalf("slot overflowed posting window [09:00, 10:00): got %s (%s)", clock, ts)
	}

	// MinGapDays=2 with a post already on 2026-12-09 must skip 2026-12-10 and land on 2026-12-11.
	gapped, err := ComputeScheduleSlot(ScheduleInput{
		Now:               now,
		TargetTimezone:    "UTC",
		WindowStart:       "09:00",
		WindowEnd:         "21:00",
		MaxPostsPerDay:    1,
		MinGapDays:        2,
		ExistingDayCounts: map[string]int{"2026-12-09": 1},
	}, func(_, _ int) int { return 0 })
	if err != nil {
		t.Fatal(err)
	}
	if got := gapped.UTC().Format("2006-01-02"); got != "2026-12-11" {
		t.Fatalf("expected 2-day Ramp-Up gap to land on 2026-12-11, got %s", got)
	}
}
