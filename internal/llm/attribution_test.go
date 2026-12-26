package llm

import (
	"context"
	"testing"
)

// The job key joins the calls to a video created later. A cached answer returns the same key.
func TestUsageCarriesJobAndVariant(t *testing.T) {
	f := newShieldFarm(t, nil)
	f.cache = NewCache(t.TempDir())
	f.reply = func(call int) (int, string) {
		if call == 1 {
			return 200, badJSON
		}
		return 200, okReply
	}
	ctx := context.Background()
	prompt := LoadedPrompt{ID: "topic_storyboard", SHA256: "a", Raw: "Test {{correction_feedback}}", Placeholders: []string{"correction_feedback"}}
	ask := func(req GenerateRequest) {
		t.Helper()
		req.Prompt = prompt
		if _, _, err := CompleteJSON[struct{ OK bool }](ctx, f.Client, req, nil); err != nil {
			t.Fatal(err)
		}
	}
	var first, cached string
	ask(GenerateRequest{SourceID: "src_one", Job: &first})
	ask(GenerateRequest{SourceID: "src_one", Job: &cached})
	if f.calls != 2 || first == "" || first != cached {
		t.Fatal(f.calls, first, cached)
	}
	if err := f.store.LinkUsage(ctx, first, "v1"); err != nil {
		t.Fatal(err)
	}
	ask(GenerateRequest{SourceID: "src_two", VariantID: "v2"})
	for id, want := range map[string]int{"v1": 2, "v2": 1} {
		if u, err := f.store.VideoUsage(ctx, id); err != nil || u.Calls != want {
			t.Fatal(id, u, err)
		}
	}
}
