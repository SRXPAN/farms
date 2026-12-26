package pipeline

import (
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"farms/internal/db"
)

// A refill asks for other words and deeper results, and never for a video that was downloaded once.
func TestFootageRefill(t *testing.T) {
	f := newMoneyFarm(t, func(string, int) string { return `{"shots":[]}` })
	ctx := context.Background()
	search := func() (ScoutResult, map[string]any, error) {
		t.Helper()
		res, err := f.scoutTopic(ctx, f.topic.ID)
		return res, readRequest(t, filepath.Join(f.Root, "temp", f.topic.ID, "scout", "request.json")), err
	}
	skips := func(req map[string]any, url string) bool {
		for _, u := range req["exclude_urls"].([]any) {
			if u == url {
				return true
			}
		}
		return false
	}

	res, first, err := search()
	if err != nil || res.ShotsAdded != 16 || first["per_query"].(float64) != 2 || !skips(first, "https://youtu.be/a") {
		t.Fatal(res, first, err)
	}
	// The gallery may be emptied, the download history stays.
	if _, err := f.Store.Writer().Exec("DELETE FROM topic_shots WHERE source_url='https://youtu.be/gta6'"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PIPE_SCOUT_EMPTY", "1")
	res, second, err := search()
	if err != nil || len(res.Warnings) != 1 || !skips(second, "https://youtu.be/gta6") || second["per_query"].(float64) <= 2 {
		t.Fatal(res, second, err)
	}
	if first["modifiers"].([]any)[0] == second["modifiers"].([]any)[0] {
		t.Fatal("the refill repeats the same search")
	}
	topic, err := f.Store.GetTopic(ctx, f.topic.ID)
	if err != nil || topic.Status != db.TopicReady || topic.ScoutRound != 2 {
		t.Fatalf("a topic with footage must stay usable: %+v %v", topic, err)
	}
	if _, third, err := search(); err != nil || !skips(third, "https://youtu.be/teaser") {
		t.Fatal("a video without usable shots was requested again", third, err)
	}

	empty, err := f.Store.CreateTopic(ctx, "brand_en", "Nothing", nil, regressNow)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.scoutTopic(ctx, empty.ID); err == nil {
		t.Fatal("a topic without any footage must report the failed search")
	}
}

// One button: footage is searched only when it is missing, then one video is written and rendered.
func TestMakeTopicVideo(t *testing.T) {
	scenes := 12
	f := newMoneyFarm(t, func(prompt string, call int) string {
		if prompt != "" { // a message with pictures is a list of parts and arrives empty
			return storyReply("Angle "+strconv.Itoa(call), plainCaption, scenes)
		}
		scenes = 7 // little footage: a shorter video is ordered
		var shots []string
		for n := range 16 {
			shots = append(shots, fmt.Sprintf(`{"n":%d,"tags":["city","night"],"is_clean":true}`, n+1))
		}
		return `{"shots":[` + strings.Join(shots, ",") + `]}`
	})
	ctx := context.Background()
	gen, sum, err := f.makeOrder(ctx, "boot", f.topic.ID, StoryOrder{})
	if err != nil || len(gen.Created) != 1 || sum.VariantsRendered != 1 {
		t.Fatalf("make: %+v %+v %v", gen, sum, err)
	}
	if topic, err := f.Store.GetTopic(ctx, f.topic.ID); err != nil || topic.ScoutRound != 0 {
		t.Fatalf("a topic with footage must not search again: %+v %v", topic, err)
	}

	// The step by step maker: footage is found first, then the script waits for its author.
	fresh, err := f.Store.CreateTopic(ctx, "brand_en", "Another game", nil, regressNow)
	if err != nil {
		t.Fatal(err)
	}
	held, err := f.orderWithFootage(ctx, fresh.ID, StoryOrder{Hold: true})
	if err != nil || len(held.Created) != 1 {
		t.Fatalf("draft: %+v %v", held, err)
	}
	if v, err := f.Store.GetVariantView(ctx, held.Created[0]); err != nil || !v.StoryboardHold || v.Status != "MUTATED" || v.VideoPath != nil {
		t.Fatalf("a draft must wait without a render: %+v %v", v, err)
	}
	if topic, err := f.Store.GetTopic(ctx, fresh.ID); err != nil || topic.ScoutRound != 1 {
		t.Fatalf("a topic without footage must search once: %+v %v", topic, err)
	}

	empty, err := f.Store.CreateTopic(ctx, "brand_en", "Nothing", nil, regressNow)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PIPE_SCOUT_EMPTY", "1")
	before := len(f.prompts)
	if gen, _, err = f.makeOrder(ctx, "boot", empty.ID, StoryOrder{}); err == nil || len(gen.Created) != 0 {
		t.Fatal("no footage was found, the caller must know", gen, err)
	}
	if topic, _ := f.Store.GetTopic(ctx, empty.ID); topic.ScoutRound != 1 || len(f.prompts) != before {
		t.Fatalf("expected one search and no script call: %+v", topic)
	}
}
