package pipeline

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"farms/internal/db"
	"farms/internal/llm"
)

func TestAutoScout(t *testing.T) {
	for _, tc := range []struct {
		clean, after int
		want         string
	}{{0, 10, "sg"}, {8, 0, "g"}, {2, 4, "s"}} {
		calls := ""
		err := autoGenerate(context.Background(), db.AutoTopic{Clean: tc.clean, Min: 8}, func() (int, error) { calls += "s"; return tc.after, nil }, func() error { calls += "g"; return nil })
		if calls != tc.want || (err != nil) != (tc.want == "s") {
			t.Fatal(calls, err)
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
