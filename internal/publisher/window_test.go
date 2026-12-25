package publisher

import (
	"context"
	"strings"
	"testing"
)

// The weekly grid of the channel studio decides at the moment of sending, not the old daily window.
func TestWeeklyHoursGateSending(t *testing.T) {
	ctx := context.Background()
	s, id, _ := fixture(t, "youtube")
	a, _ := s.Store.PublisherAccount(ctx, id)
	rows, _ := s.Store.ListBrowserPublications(ctx, "")
	p := rows[0].Publication
	a.Timezone, a.PostingWindowStart, a.PostingWindowEnd = "UTC", "09:00", "21:00"
	if err := s.allowed(ctx, a, p, 0); err != nil {
		t.Fatal("12:00 UTC is inside the daily window", err)
	}
	// 2026-01-01 is a Thursday: close 12h on Thursday, open everything else.
	mask := []byte(strings.Repeat("1", 168))
	mask[3*24+12] = '0'
	if err := s.Store.SetPostingHours(ctx, id, string(mask), s.now()); err != nil {
		t.Fatal(err)
	}
	if err := s.allowed(ctx, a, p, 0); err == nil || !strings.Contains(err.Error(), "годинами") {
		t.Fatal("a closed hour of the weekly grid must stop sending", err)
	}
	a.PostingWindowStart, a.PostingWindowEnd = "20:00", "21:00"
	mask[3*24+12] = '1'
	if err := s.Store.SetPostingHours(ctx, id, string(mask), s.now()); err != nil {
		t.Fatal(err)
	}
	if err := s.allowed(ctx, a, p, 0); err != nil {
		t.Fatal("an open grid hour wins over the old window", err)
	}
}
