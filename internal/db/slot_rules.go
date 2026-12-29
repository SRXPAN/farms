package db

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"farms/internal/orchestrator"
)

// The hand of a person, the autopilot and the calendar follow one set of rules for the time of a post.

// Two posts of one channel never stand closer than this.
const slotGap = 30 * time.Minute

// Zone is the time zone of a channel, UTC when its name is unknown.
func Zone(name string) *time.Location {
	if loc, err := time.LoadLocation(strings.TrimSpace(name)); err == nil {
		return loc
	}
	return time.UTC
}

// Problem tells in words why a post may not stand at this time, or nothing. self is the post that moves, empty for
// a new one.
func (c ChannelSlots) Problem(at, now time.Time, self string) error {
	if at.Before(now.Add(-2 * time.Minute)) {
		return errors.New("цей час уже минув")
	}
	warm := orchestrator.EffectiveWarmup(c.Status, c.WarmupStartedAt, c.WarmupDays, c.MaxPerDay, now)
	if !warm.Allowed {
		return errors.New("канал зараз не приймає публікацій: перевірте його стан")
	}
	loc := Zone(c.Timezone)
	local := at.In(loc)
	if err := c.openAt(local); err != nil {
		return err
	}
	day, was, used := local.Format(time.DateOnly), "", 0
	counts := map[string]int{}
	for _, t := range c.Taken {
		if self != "" && t.ID == self { // a place offered a moment ago has no post yet, so it has no ID
			was = t.At.In(loc).Format(time.DateOnly)
			continue
		}
		if at.Sub(t.At).Abs() < slotGap {
			return fmt.Errorf("у цьому каналі вже є публікація о %s: між ними має бути щонайменше 30 хвилин", t.At.In(loc).Format("15:04"))
		}
		counts[t.At.In(loc).Format(time.DateOnly)]++
	}
	if day == was { // the day already counts this post
		return nil
	}
	if used = counts[day]; used >= warm.MaxPerDay {
		return fmt.Errorf("на %s канал уже має %d з %d публікацій", local.Format("02.01"), used, warm.MaxPerDay)
	}
	for d := 1; d < warm.MinGapDays; d++ {
		if counts[local.AddDate(0, 0, d).Format(time.DateOnly)]+counts[local.AddDate(0, 0, -d).Format(time.DateOnly)] > 0 {
			return fmt.Errorf("канал ще розігрівається: одна публікація на %d дні", warm.MinGapDays)
		}
	}
	return nil
}

// openAt checks the weekly hours of the channel or, without them, its daily window.
func (c ChannelSlots) openAt(local time.Time) error {
	if len(c.Hours) == 168 {
		if !orchestrator.OpenHour(c.Hours, local) {
			return errors.New("у цю годину канал закритий за своїм розкладом: " + c.Timezone)
		}
		return nil
	}
	from, to := c.WindowStart, c.WindowEnd
	if from == "" {
		from = "09:00"
	}
	if to == "" {
		to = "21:00"
	}
	if from >= to {
		return fmt.Errorf("години каналу записано навпаки, з %s до %s: виправте їх у налаштуваннях каналу", from, to)
	}
	if hm := local.Format("15:04"); hm < from || hm >= to {
		return fmt.Errorf("канал приймає публікації з %s до %s за часом %s", from, to, c.Timezone)
	}
	return nil
}

// Free offers the nearest time that passes every check.
func (c ChannelSlots) Free(in orchestrator.ScheduleInput, now time.Time) (time.Time, error) {
	loc := Zone(c.Timezone)
	in.Now, in.TargetTimezone, in.WindowStart, in.WindowEnd, in.WeekHours = now, loc.String(), c.WindowStart, c.WindowEnd, c.Hours
	warm := orchestrator.EffectiveWarmup(c.Status, c.WarmupStartedAt, c.WarmupDays, c.MaxPerDay, now)
	if !warm.Allowed {
		return time.Time{}, errors.New("канал зараз не приймає публікацій: перевірте його стан")
	}
	in.MaxPostsPerDay, in.MinGapDays, in.ExistingDayCounts = warm.MaxPerDay, warm.MinGapDays, map[string]int{}
	for _, t := range c.Taken {
		in.ExistingDayCounts[t.At.In(loc).Format(time.DateOnly)]++
	}
	at, err := orchestrator.ComputeScheduleSlot(in, nil)
	if err != nil {
		return time.Time{}, errors.New("у найближчі 30 днів вільного часу в каналі немає")
	}
	at = at.Truncate(time.Minute)
	for end := at.AddDate(0, 0, 30); at.Before(end); at = at.Add(10 * time.Minute) {
		if c.Problem(at, now, "") == nil {
			return at, nil
		}
	}
	return time.Time{}, errors.New("у найближчі 30 днів вільного часу в каналі немає")
}
