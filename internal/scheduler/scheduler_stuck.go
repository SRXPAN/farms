package scheduler

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

// stuckAfter is how late an automatic slot may be before the owner hears about it.
const stuckAfter = 2 * time.Hour

// stuckRepeat spaces reminders about the same stuck slots; a newly stuck slot alerts at once.
const stuckRepeat = 6 * time.Hour

// checkStuck turns silent publishing blocks into one Telegram alert. The publisher only counts
// blocked items, so without this a channel that lost its session or proxy stays quiet for days.
func (l *Loop) checkStuck(ctx context.Context, now time.Time) error {
	list, err := l.Options.Store.StuckPublications(ctx, now.Add(-stuckAfter))
	if err != nil || ctx.Err() != nil {
		return err
	}
	ids := make([]string, 0, len(list))
	for _, p := range list {
		ids = append(ids, p.ID)
	}
	sort.Strings(ids)
	l.mu.Lock()
	fresh := false
	for _, id := range ids {
		if !l.stuckSeen[id] {
			fresh = true
		}
	}
	due := len(ids) > 0 && (fresh || now.Sub(l.stuckAt) >= stuckRepeat)
	l.stuckSeen = map[string]bool{}
	for _, id := range ids {
		l.stuckSeen[id] = true
	}
	if due {
		l.stuckAt = now
	}
	l.mu.Unlock()
	if !due {
		return nil
	}
	lines, seen := []string{}, map[string]bool{}
	for _, p := range list {
		if seen[p.Channel] || len(lines) == 5 {
			continue
		}
		seen[p.Channel] = true
		lines = append(lines, fmt.Sprintf("%s @%s: %s", p.Platform, strings.TrimPrefix(p.Handle, "@"), p.Reason))
	}
	msg := fmt.Sprintf("Публікація стоїть: %d слотів прострочено понад 2 год.\n%s", len(list), strings.Join(lines, "\n"))
	if l.Warn != nil {
		l.Warn(msg)
	}
	l.Options.Bot.Notify(ctx, "publisher:stuck", msg, "")
	return nil
}
