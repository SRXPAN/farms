package db

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestShotCreditsAreCleanAndSurviveCloning(t *testing.T) {
	s, b := openTopicStore(t)
	ctx, now := context.Background(), time.Now()
	one, err := s.CreateTopic(ctx, b.ID, "One", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	two, err := s.CreateTopic(ctx, b.ID, "Two", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := s.InsertTopicShots(ctx, one.ID, []TopicShot{
		{FilePath: "a.mp4", ThumbPath: "a.jpg", DurationMs: 3000, Author: " Ann\n\x00 Lee ", License: "CC BY https://e.test/l?token=SECRET&v=4"},
		{FilePath: "b.mp4", ThumbPath: "b.jpg", DurationMs: 3000, Author: strings.Repeat("я", 500)},
	}, now)
	if err != nil || len(rows) != 2 {
		t.Fatal(rows, err)
	}
	if rows[0].Author != "Ann Lee" || rows[0].License != "CC BY https://e.test/l?v=4" || rows[1].License != "" || len([]rune(rows[1].Author)) != maxCreditRunes {
		t.Fatalf("%q %q %q", rows[0].Author, rows[0].License, rows[1].License)
	}
	if err := s.MarkTopicShot(ctx, rows[0].ID, true); err != nil {
		t.Fatal(err)
	}
	// The donor row is the authority, whatever the caller passes.
	clone, err := s.InsertTopicShots(ctx, two.ID, []TopicShot{{SharedFrom: rows[0].ID, FilePath: "a.mp4", ThumbPath: "a.jpg", DurationMs: 3000, Author: "Wrong"}}, now)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.GetTopicShot(ctx, clone[0].ID)
	if err != nil || got.Author != "Ann Lee" || got.License != rows[0].License {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestVideoUsageLinksOnceAndKeepsTotals(t *testing.T) {
	s, b := openTopicStore(t)
	ctx, now := context.Background(), time.Now()
	n := func(v int64) *int64 { return &v }
	add := func(u Usage) {
		t.Helper()
		u.At, u.Model, u.Brands, u.Success = now, "m", []string{b.ID}, true
		if err := s.RecordUsage(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	add(Usage{Job: "j1", Micro: n(300)})
	add(Usage{Job: "j1", Micro: n(200)})
	add(Usage{Micro: n(50)}) // no job: never linked
	if err := s.LinkUsage(ctx, "", "v1"); err != nil {
		t.Fatal(err)
	}
	expect := func(id string, calls int, cost *int64, text string) {
		t.Helper()
		u, err := s.VideoUsage(ctx, id)
		if err != nil || u.Calls != calls || (u.CostMicro == nil) != (cost == nil) || cost != nil && *cost != *u.CostMicro || !strings.HasPrefix(u.String(), text) {
			t.Fatalf("%s: %+v %q %v", id, u, u, err)
		}
	}
	expect("v1", 0, nil, "невідома")
	for _, id := range []string{"v1", "v2"} { // a second video from the cached script had no calls of its own
		if err := s.LinkUsage(ctx, "j1", id); err != nil {
			t.Fatal(err)
		}
	}
	expect("v1", 2, n(500), "500 micro-USD")
	expect("v2", 0, nil, "невідома")
	add(Usage{VariantID: "v3", Local: true, Micro: n(0)})
	expect("v3", 1, n(0), "0 micro-USD: локальна")
	add(Usage{VariantID: "v3"})
	expect("v3", 2, nil, "щонайменше 0")
	add(Usage{VariantID: "v4"})
	expect("v4", 1, nil, "невідома")
	var total, shares int64
	if err := s.Reader().QueryRow(`SELECT (SELECT sum(cost_micro) FROM llm_usage),(SELECT sum(amount_micro) FROM usage_share)`).Scan(&total, &shares); err != nil || total != 550 || shares != 550 {
		t.Fatal(total, shares, err)
	}
}
