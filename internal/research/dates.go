package research

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	monthRoots = []string{"січн", "лютого", "берез", "квітн", "травн", "червн", "липн", "серпн", "вересн", "жовтн", "листопад", "грудн"}
	monthNames = `January|February|March|April|May|June|July|August|September|October|November|December|(?i:січня|лютого|березня|квітня|травня|червня|липня|серпня|вересня|жовтня|листопада|грудня)`
	isoDate    = regexp.MustCompile(`\b(\d{4})-(\d{2})-(\d{2})\b`)
	dotDate    = regexp.MustCompile(`\b(\d{1,2})\.(\d{1,2})\.(\d{4})\b`)
	dayMonth   = regexp.MustCompile(`\b(\d{1,2})(?:st|nd|rd|th)?\s+(` + monthNames + `)(?:\s+(\d{4}))?`)
	monthDay   = regexp.MustCompile(`(` + monthNames + `)\s+(\d{1,2})(?:st|nd|rd|th)?\b(?:,?\s+(\d{4}))?`)
	relative   = regexp.MustCompile(`(?i)(^|[^\p{L}])(today|сьогодні)($|[^\p{L}])`)
)

func date(raw string) (time.Time, bool) {
	for _, layout := range []string{time.RFC3339, time.DateOnly, time.RFC1123Z, time.RFC1123} {
		if d, err := time.Parse(layout, strings.TrimSpace(raw)); err == nil {
			return d.UTC(), true
		}
	}
	return time.Time{}, false
}

// inFuture compares a bare date with the calendar of the market, a full time with the clock.
func inFuture(raw string, published, now time.Time, zone string) bool {
	if len(strings.TrimSpace(raw)) > len(time.DateOnly) {
		return published.After(now.Add(5 * time.Minute))
	}
	if loc, err := time.LoadLocation(zone); err == nil {
		now = now.In(loc)
	}
	return raw > now.Format(time.DateOnly)
}

func month(name string) int {
	low := strings.ToLower(name)
	for i, root := range monthRoots {
		if strings.HasPrefix(low, root) || strings.HasPrefix(low, strings.ToLower(time.Month(i+1).String())) {
			return i + 1
		}
	}
	return 0
}

// readDates replaces every written date with one canonical form, so that «27 грудня 2026» equals
// 2026-12-27. A date without a year takes the closest one to the publication. Without a publication
// date it stays incomplete (--12-27). The event is the first complete date of the sentence.
func readDates(text string, published time.Time, dated bool) (canon, event string, broken bool) {
	put := func(y, m, d int) string {
		if y == 0 && dated {
			for _, try := range []int{published.Year(), published.Year() + 1, published.Year() - 1} {
				if gap := time.Date(try, time.Month(m), d, 0, 0, 0, 0, time.UTC).Sub(published); gap.Abs() < 183*24*time.Hour {
					y = try
					break
				}
			}
		}
		probe := y
		if y == 0 {
			probe = 2024 // a leap year accepts every real day
		}
		if t := time.Date(probe, time.Month(m), d, 0, 0, 0, 0, time.UTC); m < 1 || int(t.Month()) != m || t.Day() != d {
			broken = true
		}
		if y == 0 {
			return fmt.Sprintf("--%02d-%02d", m, d)
		}
		return fmt.Sprintf("%04d-%02d-%02d", y, m, d)
	}
	num := func(s string) int { n, _ := strconv.Atoi(s); return n }
	sub := func(re *regexp.Regexp, build func(m []string) string) {
		canon = re.ReplaceAllStringFunc(canon, func(s string) string { return " " + build(re.FindStringSubmatch(s)) + " " })
	}
	canon = text
	sub(dotDate, func(m []string) string { return put(num(m[3]), num(m[2]), num(m[1])) })
	sub(dayMonth, func(m []string) string { return put(num(m[3]), month(m[2]), num(m[1])) })
	sub(monthDay, func(m []string) string { return put(num(m[3]), month(m[1]), num(m[2])) })
	for _, m := range isoDate.FindAllStringSubmatch(canon, -1) {
		put(num(m[1]), num(m[2]), num(m[3]))
	}
	event = isoDate.FindString(canon)
	if event == "" && dated && relative.MatchString(text) {
		event = published.Format(time.DateOnly)
	}
	return canon, event, broken
}
