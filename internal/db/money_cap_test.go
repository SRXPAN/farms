package db

import (
	"errors"
	"sync"
	"testing"
	"time"
)

// The money of a request is set aside before it is sent: windows that ask at one moment share one limit, and a request that
// was cut off keeps its place in the month until its answer is known.
func TestTheLastDollarIsSpentOnce(t *testing.T) {
	f := newDecisionFarm(t)
	ctx, now := t.Context(), time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	// The worst case of one request: 100 tokens of text for 1 and 200 of an answer for 2 make 500. Two fit into 1100.
	limit := MoneyCap{Micro: 1100, Input: 1, Output: 2, Prompt: 100}
	ask := func(at time.Time) (int64, error) {
		return f.ReserveTokens(ctx, at, "job", 300, 1_000_000, 1_000_000, limit)
	}
	first, err := ask(now)
	if err != nil {
		t.Fatal(err)
	}
	// It is under way. Its text and its answer are not told apart yet, so all of it counts by the dearer price: 600.
	var wg sync.WaitGroup
	results := make([]error, 8)
	for i := range results {
		wg.Go(func() { _, results[i] = ask(now) })
	}
	wg.Wait()
	sent := 0
	for _, err := range results {
		if err == nil {
			sent++
		} else if !errors.Is(err, ErrMonthlyCap) {
			t.Fatal(err)
		}
	}
	if sent != 1 {
		t.Fatalf("%d of 8 requests have gone out, there was money for one", sent)
	}
	if _, err := ask(now.AddDate(0, 0, 5)); !errors.Is(err, ErrMonthlyCap) {
		t.Fatal("a request without an answer is forgotten on another day", err)
	}
	if _, err := ask(now.AddDate(0, 1, 0)); err != nil {
		t.Fatal("a new month has its own money", err)
	}
	// The answer was short: the rest of the money comes back.
	tokens, cost := int64(110), int64(120)
	if err := f.RecordUsage(ctx, Usage{At: now, Model: "m", Success: true, Reservation: first, BilledTokens: &tokens, Input: &tokens, Output: new(int64), Micro: &cost}); err != nil {
		t.Fatal(err)
	}
	f.exec("UPDATE llm_reservations SET tokens=0 WHERE usage_id IS NULL")
	if _, err := ask(now); err != nil {
		t.Fatal(err)
	}
}
