package llm

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"farms/internal/config"
)

func TestCacheKeyWithModelDistinctKeysAndFiles(t *testing.T) {
	prompt := LoadedPrompt{
		ID:           "extract_clips",
		SHA256:       "deadbeef",
		Raw:          "Analyze {{topic}} {{correction_feedback}}",
		Placeholders: []string{"topic", "correction_feedback"},
	}
	vars := map[string]string{"topic": "golang", "correction_feedback": ""}
	rendered, err := prompt.Render(vars)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}

	flashKey := CacheKeyWithModel(prompt, "gemini-2.5-flash", rendered)
	proKey := CacheKeyWithModel(prompt, "gemini-2.5-pro", rendered)
	if flashKey == proKey {
		t.Fatalf("expected distinct cache keys for different models, both got %q", flashKey)
	}

	var calls atomic.Int32
	hc := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		n := calls.Add(1)
		body := `{"choices":[{"message":{"content":"{\"model_tag\":\"flash\"}"}}]}`
		if n > 1 {
			body = `{"choices":[{"message":{"content":"{\"model_tag\":\"pro\"}"}}]}`
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(body)),
		}, nil
	})}

	cache := NewCache(filepath.Join(t.TempDir(), "cache"))
	makeClient := func(model string) *Client {
		c := NewClient(config.Config{
			LLMProvider: "openai",
			LLMBaseURL:  "https://api.example.com/v1",
			LLMAPIKey:   "sk-test-1234",
			LLMModel:    model,
		}, cache, nil)
		c.httpClient = hc
		return c
	}

	type outT struct {
		ModelTag string `json:"model_tag"`
	}
	ctx := context.Background()
	req := GenerateRequest{
		SourceID: "src_model_iso",
		Prompt:   prompt,
		Vars:     map[string]string{"topic": "golang"},
	}

	flashClient := makeClient("gemini-2.5-flash")
	outFlash, hitFlash, err := CompleteJSON[outT](ctx, flashClient, req, nil)
	if err != nil || hitFlash || outFlash.ModelTag != "flash" {
		t.Fatalf("flash call failed: out=%+v hit=%v err=%v", outFlash, hitFlash, err)
	}

	proClient := makeClient("gemini-2.5-pro")
	outPro, hitPro, err := CompleteJSON[outT](ctx, proClient, req, nil)
	if err != nil || hitPro || outPro.ModelTag != "pro" || calls.Load() != 2 {
		t.Fatalf("pro call must miss flash cache: out=%+v hit=%v calls=%d err=%v", outPro, hitPro, calls.Load(), err)
	}

	// Verify two distinct cache files exist on disk matching CacheKeyWithModel.
	dir := filepath.Join(cache.RootDir, "src_model_iso", "llm")
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 2 {
		t.Fatalf("expected 2 distinct cache files in %s, got %v (err=%v)", dir, entries, err)
	}
	names := map[string]bool{}
	for _, e := range entries {
		names[e.Name()] = true
	}
	if !names[flashKey+".json"] || !names[proKey+".json"] {
		t.Fatalf("cache files %v do not match expected model keys (%s.json, %s.json)", names, flashKey, proKey)
	}

	// Repeat flash call must hit flash cache without an HTTP request.
	outFlash2, hitFlash2, err := CompleteJSON[outT](ctx, flashClient, req, nil)
	if err != nil || !hitFlash2 || outFlash2.ModelTag != "flash" || calls.Load() != 2 {
		t.Fatalf("expected flash cache hit: out=%+v hit=%v calls=%d err=%v", outFlash2, hitFlash2, calls.Load(), err)
	}
}
