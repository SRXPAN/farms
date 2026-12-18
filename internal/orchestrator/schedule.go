package orchestrator

import (
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"
	"time"
)

// ScheduleInput defines parameters for computing a staggered Drip-Feed + Jitter publication timestamp.
type ScheduleInput struct {
	Now                time.Time
	TargetTimezone     string
	WindowStart        string
	WindowEnd          string
	MaxPostsPerDay     int
	BrandOrderIndex    int
	PlatformOrderIndex int
	MaxBrandsPerDay    int
	JitterMin          int
	JitterMax          int
	MinGapDays         int // Ramp-Up spacing: e.g. 2 means at most 1 post every 2 local days
	ExistingDayCounts  map[string]int
	// WeekHours, when set, replaces the window: 168 flags of open local hours, Monday 00h first.
	WeekHours string
}

// ComputeScheduleSlot selects a UTC publication timestamp obeying Drip-Feed brand staggering,
// target timezone posting windows, daily account limits, inter-platform spacing, and Jitter.
func ComputeScheduleSlot(in ScheduleInput, jitterFn func(minMin, maxMin int) int) (time.Time, error) {
	tzName := strings.TrimSpace(in.TargetTimezone)
	if tzName == "" {
		tzName = "UTC"
	}
	loc, err := time.LoadLocation(tzName)
	if err != nil {
		return time.Time{}, fmt.Errorf("невідома таймзона %q: %w", tzName, err)
	}

	startHH, startMM, err := parseHHMM(in.WindowStart, 9, 0)
	if err != nil {
		return time.Time{}, err
	}
	endHH, endMM, err := parseHHMM(in.WindowEnd, 21, 0)
	if err != nil {
		return time.Time{}, err
	}
	if endHH*60+endMM <= startHH*60+startMM {
		return time.Time{}, fmt.Errorf("posting_window_end (%s) має бути пізніше за start (%s)", in.WindowEnd, in.WindowStart)
	}

	maxPosts := in.MaxPostsPerDay
	if maxPosts <= 0 {
		maxPosts = 2
	}
	maxBrandsDay := in.MaxBrandsPerDay
	if maxBrandsDay <= 0 {
		maxBrandsDay = 2
	}

	if jitterFn == nil {
		jitterFn = defaultJitter
	}
	jitter := jitterFn(in.JitterMin, in.JitterMax)
	if in.JitterMax >= in.JitterMin {
		if jitter < in.JitterMin {
			jitter = in.JitterMin
		} else if jitter > in.JitterMax {
			jitter = in.JitterMax
		}
	}

	localNow := in.Now.In(loc)
	baseDay := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 0, 0, 0, 0, loc)
	dayOffset := 0
	if in.BrandOrderIndex > 0 {
		dayOffset = in.BrandOrderIndex / maxBrandsDay
	}

	platformStagger := time.Duration(max(0, in.PlatformOrderIndex)) * 25 * time.Minute

	minGap := in.MinGapDays
	if minGap < 1 {
		minGap = 1
	}
	for d := dayOffset; d < dayOffset+30; d++ {
		day := baseDay.AddDate(0, 0, d)
		dateKey := day.Format("2006-01-02")
		used := 0
		if in.ExistingDayCounts != nil {
			used = in.ExistingDayCounts[dateKey]
		}
		if used >= maxPosts {
			continue
		}
		if minGap > 1 && (used > 0 || hasNeighborDayPost(in.ExistingDayCounts, day, minGap-1)) {
			continue
		}

		if len(in.WeekHours) == 168 {
			hours := weekHours(in.WeekHours, day)
			if len(hours) == 0 {
				continue
			}
			shift := platformStagger + time.Duration(jitter)*time.Minute
			if candidate, ok := hourSlot(day, hours, used, maxPosts, shift, localNow, d == 0); ok {
				return candidate.UTC(), nil
			}
			continue
		}
		winStart := time.Date(day.Year(), day.Month(), day.Day(), startHH, startMM, 0, 0, loc)
		winEnd := time.Date(day.Year(), day.Month(), day.Day(), endHH, endMM, 0, 0, loc)
		if !winEnd.After(winStart) {
			continue
		}
		if d == 0 && !localNow.Before(winEnd) {
			continue
		}

		winSpan := winEnd.Sub(winStart)
		slotStep := winSpan / time.Duration(maxPosts)
		slotCenter := winStart.Add(time.Duration(used)*slotStep + slotStep/2)
		candidate := slotCenter.Add(platformStagger).Add(time.Duration(jitter) * time.Minute)
		if candidate.Before(winStart) {
			candidate = winStart
		}
		if d == 0 && !candidate.After(localNow) {
			candidate = localNow.Add(5*time.Minute + platformStagger)
		}
		// Never overflow posting_window_end after stagger + jitter.
		if !candidate.Before(winEnd) {
			clamped := winEnd.Add(-time.Minute)
			if clamped.Before(winStart) || (d == 0 && !clamped.After(localNow)) {
				continue
			}
			candidate = clamped
		}
		return candidate.UTC(), nil
	}

	return time.Time{}, fmt.Errorf("не знайдено вільного слота в розкладі протягом 30 днів для %s", tzName)
}

func hasNeighborDayPost(counts map[string]int, day time.Time, radius int) bool {
	if len(counts) == 0 || radius <= 0 {
		return false
	}
	for delta := -radius; delta <= radius; delta++ {
		if delta == 0 {
			continue
		}
		if counts[day.AddDate(0, 0, delta).Format("2006-01-02")] > 0 {
			return true
		}
	}
	return false
}

func defaultJitter(minMin, maxMin int) int {
	if maxMin <= minMin {
		return minMin
	}
	return minMin + rand.IntN(maxMin-minMin+1)
}

func parseHHMM(raw string, defH, defM int) (int, int, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return defH, defM, nil
	}
	parts := strings.Split(s, ":")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("очікується HH:MM, отримано %q", raw)
	}
	hh, err1 := strconv.Atoi(parts[0])
	mm, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || hh < 0 || hh > 23 || mm < 0 || mm > 59 {
		return 0, 0, fmt.Errorf("некоректний час %q", raw)
	}
	return hh, mm, nil
}
