package pipeline

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"farms/internal/db"
	"farms/internal/llm"
	"farms/internal/monetize"
)

func TestAutoScout(t *testing.T) {
	offline := errors.New("offline")
	for _, tc := range []struct {
		name         string
		topic        db.AutoTopic
		clean, fresh int // stock after every search
		scoutErr     error
		want         string
	}{
		{"new topic", db.AutoTopic{Min: 8}, 10, 10, nil, "sg"},
		{"enough fresh shots", db.AutoTopic{Min: 8, Clean: 30, Fresh: 8}, 0, 0, nil, "g"},
		{"all shots already used", db.AutoTopic{Min: 8, Clean: 30, Fresh: 2}, 50, 22, nil, "sg"},
		{"nothing new to find, reuse", db.AutoTopic{Min: 8, Clean: 30}, 30, 0, nil, "sssg"},
		{"search offline, reuse", db.AutoTopic{Min: 8, Clean: 30}, 0, 0, offline, "sg"},
		{"search offline, no footage", db.AutoTopic{Min: 8, Clean: 2}, 0, 0, offline, "s"},
		{"too little footage", db.AutoTopic{Min: 8}, 4, 4, nil, "sss"},
		{"long videos need more shots", db.AutoTopic{Min: 8, Clean: 10, Fresh: 10, Preset: monetize.Rewards70}, 20, 20, nil, "sg"},
	} {
		calls := ""
		err := autoGenerate(context.Background(), tc.topic, func() (int, int, error) { calls += "s"; return tc.clean, tc.fresh, tc.scoutErr },
			func() error { calls += "g"; return nil })
		if calls != tc.want || (err == nil) != strings.HasSuffix(tc.want, "g") {
			t.Errorf("%s: calls %q, err %v", tc.name, calls, err)
		}
	}
}

func TestScoutQueryRotates(t *testing.T) {
	first, depth := scoutQuery(nil, 0)
	if !slices.Equal(first, DefaultTopicModifiers) || depth != 2 {
		t.Fatal(first, depth)
	}
	seen := map[string]bool{}
	for round := 1; round <= 4; round++ {
		mods, perQuery := scoutQuery([]string{"Showcase", "my words"}, round)
		if len(mods) != queriesPerRound || perQuery <= depth || perQuery > maxResultsPerTry {
			t.Fatal(round, mods, perQuery)
		}
		for _, m := range mods {
			seen[strings.ToLower(m)] = true
		}
	}
	for _, want := range []string{"gameplay no commentary", "cinematic trailer", "showcase", "my words"} {
		if !seen[want] {
			t.Errorf("%q is never searched", want)
		}
	}
}

func TestFeedbackRendered(t *testing.T) {
	p, err := llm.LoadPrompt(filepath.Join("..", "..", "config", "prompts"), "topic_storyboard")
	if err != nil {
		t.Fatal(err)
	}
	vars := map[string]string{}
	for _, key := range p.Placeholders {
		vars[key] = "x"
	}
	vars["used_angles"] = storyMemory([]db.TopicAngle{{AngleTitle: "old"}}, "Top: leader · Avoid weak hooks: failure")
	text, e := p.Render(vars)
	if e != nil || !strings.Contains(text, "leader") || !strings.Contains(text, "old") || !strings.Contains(text, "failure") {
		t.Fatal(e)
	}
}
