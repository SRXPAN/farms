package db

import (
	"database/sql"
	"errors"
	"testing"
	"time"
)

func TestProducerReviewWindows(t *testing.T) {
	f := newProducerFarm(t)
	read := func(account, metric string, age, elapsed int) ProducerReview {
		t.Helper()
		v, err := f.ProducerReviewAt(t.Context(), f.brand, account, metric, age, f.start.Add(time.Duration(elapsed)*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if v := read("", "views", 24, 24); v.Waiting != 6 || len(v.Groups) != 0 {
		t.Fatal(v)
	}
	v := read("", "views", 24, 26)
	if len(v.Groups) != 2 || v.Waiting != 1 {
		t.Fatal(v)
	}
	w := v.Groups[0].Weeks[2]
	if w.N != 2 || *w.Median != 50 || w.Missing != 2 || w.Posts[0].URL != "https://example.test/first" {
		t.Fatal(w)
	}
	f.measure("first", 26, 600, "owner", 6500, 1)
	if n := read("two", "views", 24, 27).Groups[1].Weeks[2]; n.N != 1 || *n.Median != 400 {
		t.Fatal(n)
	}
	if n := read("one", "retention", 24, 27).Groups[0].Weeks[2]; n.N != 2 || *n.Median != 3250 {
		t.Fatal(n)
	}
	if n := read("one", "subscribers", 24, 27).Groups[0].Weeks[2]; n.N != 2 || *n.Median != 0 {
		t.Fatal(n)
	}
	if n := read("one", "views", 72, 100).Groups[0].Weeks[2]; n.N != 0 || n.Missing != 4 || n.Median != nil {
		t.Fatal(n)
	}
	if n := read("outside", "views", 24, 27); len(n.Groups) != 0 {
		t.Fatal(n)
	}
	if n := read("", "views", 168, -1); len(n.Groups) != 0 || n.Waiting != 0 {
		t.Fatal(n)
	}
	if n := read("one", "views", 24, 26+7*24); n.Groups[0].Weeks[1].N != 2 || n.Groups[0].Weeks[2].N != 0 {
		t.Fatal(n)
	}
	if _, err := f.ProducerReviewAt(t.Context(), f.brand, "", "profit", 24, f.start); err == nil {
		t.Fatal("profit inferred")
	}
}

func TestProducerReviewSignals(t *testing.T) {
	g := ReviewGroup{Genre: "news"}
	for i := range g.Weeks {
		for range 3 {
			v := int64(100 - 25*i)
			g.Weeks[i].Posts = append(g.Weeks[i].Posts, ReviewPost{Value: &v, Style: "mixed"})
		}
	}
	g.summarize()
	if !g.Decline || !g.Repeated {
		t.Fatal(g)
	}
	*g.Weeks[0].Posts[0].Value = 1000000
	*g.Weeks[1].Posts[0].Value = 100
	*g.Weeks[1].Posts[1].Value = 100
	*g.Weeks[2].Posts[0].Value = 100
	*g.Weeks[2].Posts[1].Value = 100
	*g.Weeks[2].Posts[2].Value = 0
	g.Weeks[2].Posts[2].Style = "host"
	g.summarize()
	if g.Decline || g.Repeated {
		t.Fatal("spike, single flop and mixed styles", g)
	}
	g.Weeks[1].Posts[0].Value = nil
	g.summarize()
	if g.Decline || g.Repeated || g.Weeks[1].Missing != 1 {
		t.Fatal(g)
	}
}

func TestProducerSeriesMemory(t *testing.T) {
	f := newProducerFarm(t)
	ctx := t.Context()
	add := func(b, q string) string {
		topic, err := f.CreateTopic(ctx, b, q, nil, f.start)
		if err != nil {
			t.Fatal(err)
		}
		return topic.ID
	}
	next, other := add(f.brand, "Episode two"), add(f.other, "Unrelated")
	save := func(brand, id, series string) {
		err := f.SaveProducerNote(ctx, brand, ProducerNote{TopicID: id, Series: series, Promise: "Bridge", Rejected: []string{"Taxi"}})
		if err != nil {
			t.Fatal(err)
		}
	}
	save(f.brand, "t1", "Мости")
	save(f.brand, next, "  МОСТИ ")
	save(f.other, other, "мости")
	h, err := f.StoryHistory(ctx, f.brand, next)
	if err != nil || len(h.Angles) != 1 || len(h.Notes) != 2 || h.Notes[0].Last != "Battery costs" || h.Notes[0].LastURL != "https://example.test/repeat" {
		t.Fatal(h, err)
	}
	if h, err = f.StoryHistory(ctx, f.other, other); err != nil || len(h.Angles) != 0 || len(h.Notes) != 1 || h.Notes[0].Last != "" {
		t.Fatal(h, err)
	}
	if err = f.SaveProducerNote(ctx, f.brand, ProducerNote{TopicID: other}); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if err = f.SaveProducerNote(ctx, f.brand, ProducerNote{TopicID: next}); !errors.Is(err, ErrMemoryConflict) {
		t.Fatal(err)
	}
	if err = f.SaveProducerNote(ctx, f.brand, ProducerNote{TopicID: next, Revision: 1}); err != nil {
		t.Fatal(err)
	}
	if h, err = f.StoryHistory(ctx, f.brand, next); err != nil || len(h.Angles) != 0 || h.Notes[0].Promise != "" || h.Notes[0].Last != "" {
		t.Fatal(h, err)
	}
}
