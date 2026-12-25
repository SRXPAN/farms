package orchestrator

import "time"

// weekHours returns the open hours of a local day from a 168-character mask, Monday 00h first.
func weekHours(mask string, day time.Time) []int {
	if len(mask) != 168 {
		return nil
	}
	weekday := (int(day.Weekday()) + 6) % 7
	var out []int
	for h := 0; h < 24; h++ {
		// A local hour may be skipped when daylight saving time begins.
		at := time.Date(day.Year(), day.Month(), day.Day(), h, 0, 0, 0, day.Location())
		if mask[weekday*24+h] == '1' && at.Hour() == h && at.Day() == day.Day() {
			out = append(out, h)
		}
	}
	return out
}

// hourSlot places the used-th post of a day in its open hours. Slots are spread evenly over the
// open hours; stagger and jitter move a post inside its own hour only, never into a closed one.
func hourSlot(day time.Time, hours []int, used, maxPosts int, shift time.Duration, now time.Time, today bool) (time.Time, bool) {
	at := func(h int) time.Time {
		return time.Date(day.Year(), day.Month(), day.Day(), h, 0, 0, 0, day.Location())
	}
	pos := (float64(used) + 0.5) * float64(len(hours)) / float64(maxPosts)
	idx := min(len(hours)-1, int(pos))
	start := at(hours[idx])
	candidate := start.Add(time.Duration((pos-float64(idx))*60)*time.Minute + shift)
	if candidate.Before(start) {
		candidate = start
	}
	if last := start.Add(59 * time.Minute); candidate.After(last) {
		candidate = last
	}
	if !today || candidate.After(now) {
		return candidate, true
	}
	earliest := now.Add(5*time.Minute + max(shift, 0))
	for _, h := range hours {
		from, to := at(h), at(h).Add(time.Hour)
		if earliest.Before(from) {
			return from, true
		}
		if earliest.Before(to.Add(-time.Minute)) {
			return earliest, true
		}
	}
	return time.Time{}, false
}

// OpenHour reports whether the local hour of at is open in a 168-character weekly mask, the same
// grid the scheduler plans with. Publishing checks it again right before sending.
func OpenHour(mask string, at time.Time) bool {
	if len(mask) != 168 {
		return false
	}
	weekday := (int(at.Weekday()) + 6) % 7
	return mask[weekday*24+at.Hour()] == '1'
}
