package db

import (
	"context"
	"testing"
	"time"
)

func TestProducerWeekMinutesUnknownZeroAndHistoricalAsOf(t *testing.T) {
	ctx := context.Background()
	store, _ := openMigratedTestStore(t)
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)

	b, err := store.CreateNamedBrand(ctx, Brand{
		Name: "Minutes Brand", Niche: "niche", Language: "uk-UA", MarketCountry: "UA", TargetTimezone: "Europe/Kyiv", TemplateID: "default",
	}, now)
	if err != nil {
		t.Fatal(err)
	}

	// Initially unknown (nil), never 0.
	p0, err := store.ProducerPilot(ctx, b.ID, now)
	if err != nil {
		t.Fatal(err)
	}
	if p0.Week.Minutes != nil {
		t.Fatalf("expected nil (unknown) minutes, got %v", *p0.Week.Minutes)
	}

	// Explicit 0 minutes at t1.
	t1 := now.Add(time.Minute)
	zero := 0
	if err := store.ChangePilot(ctx, b.ID, PilotChange{Revision: p0.Revision, Minutes: &zero}, t1); err != nil {
		t.Fatal(err)
	}
	p1, err := store.ProducerPilot(ctx, b.ID, t1.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if p1.Week.Minutes == nil || *p1.Week.Minutes != 0 {
		t.Fatalf("expected explicit 0 minutes, got %v", p1.Week.Minutes)
	}

	// Correction to 45 minutes at t2 must NOT overwrite the historical as-of snapshot at t1!
	t2 := now.Add(2 * time.Minute)
	fortyFive := 45
	if err := store.ChangePilot(ctx, b.ID, PilotChange{Revision: p1.Revision, Minutes: &fortyFive}, t2); err != nil {
		t.Fatal(err)
	}
	pOld, err := store.ProducerPilot(ctx, b.ID, t1.Add(30*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if pOld.Week.Minutes == nil || *pOld.Week.Minutes != 0 {
		t.Fatalf("historical snapshot overwritten: expected 0 at t1+30s, got %v", pOld.Week.Minutes)
	}
	pNew, err := store.ProducerPilot(ctx, b.ID, t2.Add(30*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if pNew.Week.Minutes == nil || *pNew.Week.Minutes != 45 {
		t.Fatalf("expected 45 at t2+30s, got %v", pNew.Week.Minutes)
	}

	// Explicit clear at t3 returns nil again while preserving earlier snapshots.
	t3 := now.Add(3 * time.Minute)
	if err := store.ChangePilot(ctx, b.ID, PilotChange{Revision: pNew.Revision, ClearMinutes: true}, t3); err != nil {
		t.Fatal(err)
	}
	pCleared, err := store.ProducerPilot(ctx, b.ID, t3.Add(30*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if pCleared.Week.Minutes != nil {
		t.Fatalf("expected nil after explicit clear, got %v", *pCleared.Week.Minutes)
	}
	pStill45, err := store.ProducerPilot(ctx, b.ID, t2.Add(30*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if pStill45.Week.Minutes == nil || *pStill45.Week.Minutes != 45 {
		t.Fatalf("clear erased historical value at t2+30s: got %v", pStill45.Week.Minutes)
	}
}
