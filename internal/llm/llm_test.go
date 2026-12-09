package llm

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"farms/internal/config"
	"farms/internal/events"
	"farms/internal/sanity"
)

func TestLoadAndRenderPromptsStrict(t *testing.T) {
	promptsDir := filepath.Join("..", "..", "config", "prompts")
	ext, err := LoadPrompt(promptsDir, "extract_clips")
	if err != nil {
		t.Fatalf("LoadPrompt(extract_clips) failed: %v", err)
	}
	capPrompt, err := LoadPrompt(promptsDir, "caption")
	if err != nil {
		t.Fatalf("LoadPrompt(caption) failed: %v", err)
	}

	rendered, err := ext.Render(map[string]string{
		"clip_count":          "5",
		"clip_min_sec":        "20",
		"clip_max_sec":        "60",
		"min_words":           "30",
		"brands_context":      "brand_a (uk-UA)",
		"excluded_ranges":     "none",
		"transcript":          "Speaker said {{literal_placeholder}} inside text.",
		"correction_feedback": "",
	})
	if err != nil {
		t.Fatalf("Render failed: %v", err)
	}
	if !strings.Contains(rendered, "{{literal_placeholder}}") {
		t.Fatalf("expected non-recursive preservation of transcript literal braces")
	}

	if _, err := capPrompt.Render(map[string]string{"language": "uk-UA"}); err == nil {
		t.Fatalf("expected error for missing placeholders")
	}
	if _, err := capPrompt.Render(map[string]string{
		"language": "uk-UA", "brand_name": "B", "niche": "N", "persona_prompt": "P",
		"cta_mode": "none", "cta_text": "", "clip_transcript": "T",
		"correction_feedback": "", "unknown_extra": "boom",
	}); err == nil {
		t.Fatalf("expected error for unknown extra key")
	}

	badDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(badDir, "broken.md"), []byte("Hello {{unclosed"), 0o644)
	if _, err := LoadPrompt(badDir, "broken"); err == nil {
		t.Fatalf("expected error for unclosed {{")
	}
}

func TestRateLimit429RetryAfterAndUnloadOllama(t *testing.T) {
	var chatHits atomic.Int32
	var gotKeepAliveZero atomic.Bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/generate" {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if v, ok := body["keep_alive"].(float64); ok && v == 0 {
				gotKeepAliveZero.Store(true)
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"done":true}`))
			return
		}
		if chatHits.Add(1) == 1 {
			w.Header().Set("Retry-After", "3")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"rate limit"}`))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"ok\":true}"}}]}`))
	}))
	defer srv.Close()

	cfg := config.Config{
		LLMProvider: "ollama",
		LLMBaseURL:  srv.URL + "/v1",
		LLMModel:    "qwen2.5:7b",
	}
	cl := NewClient(cfg, nil, events.NewRedactor())

	var mu sync.Mutex
	var slept []time.Duration
	cl.sleep = func(_ context.Context, d time.Duration) error {
		mu.Lock()
		slept = append(slept, d)
		mu.Unlock()
		return nil
	}

	if err := cl.UnloadOllama(context.Background()); err != nil {
		t.Fatalf("UnloadOllama failed: %v", err)
	}
	if !gotKeepAliveZero.Load() {
		t.Fatalf("expected keep_alive=0 request to /api/generate")
	}

	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "ping.md"), []byte("Ping {{correction_feedback}}"), 0o644)
	p, err := LoadPrompt(dir, "ping")
	if err != nil {
		t.Fatal(err)
	}
	type pingResp struct {
		OK bool `json:"ok"`
	}

	// Run 2 concurrent completions: first hits 429 Retry-After: 3, both respect shared rateLimitUntil.
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, _, gErr := CompleteJSON[pingResp](context.Background(), cl, GenerateRequest{
				Prompt: p,
				Vars:   map[string]string{},
			}, nil)
			if gErr != nil || !res.OK {
				t.Errorf("concurrent CompleteJSON failed: res=%+v err=%v", res, gErr)
			}
		}()
	}
	wg.Wait()

	mu.Lock()
	defer mu.Unlock()
	if len(slept) == 0 || slept[0] != 3*time.Second {
		t.Fatalf("expected 3s Retry-After sleep, got %v", slept)
	}
}

func TestSelfCorrectionSanityGateAndCache(t *testing.T) {
	gate, err := sanity.LoadDir(filepath.Join("..", "..", "config"))
	if err != nil {
		t.Fatal(err)
	}
	prompt, err := LoadPrompt(filepath.Join("..", "..", "config", "prompts"), "caption")
	if err != nil {
		t.Fatal(err)
	}

	var calls atomic.Int32
	var sawCorrection atomic.Bool
	rejectAll := false

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		n := calls.Add(1)
		if len(body.Messages) > 0 && strings.Contains(body.Messages[0].Content, "Previous output rejected") {
			sawCorrection.Store(true)
		}
		w.WriteHeader(http.StatusOK)
		if rejectAll || n == 1 {
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"hook_text\":\"As an AI language model\",\"caption_text\":\"Sorry, I cannot assist with that.\",\"hashtags\":[]}"}}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"hook_text\":\"Як автоматизувати контент без зайвих витрат часу\",\"caption_text\":\"Цей підхід дозволяє побудувати стабільну систему та отримати кращий результат для вашого бренду щодня.\",\"hashtags\":[\"#контент\"]}"}}]}`))
	}))
	defer srv.Close()

	cache := NewCache(t.TempDir())
	cl := NewClient(config.Config{
		LLMProvider: "openai",
		LLMBaseURL:  srv.URL + "/v1",
		LLMAPIKey:   "sk-test-1234",
		LLMModel:    "gemini-2.5-flash",
	}, cache, nil)

	type capOut struct {
		HookText    string   `json:"hook_text"`
		CaptionText string   `json:"caption_text"`
		Hashtags    []string `json:"hashtags"`
	}
	validate := func(v capOut) (capOut, error) {
		h, hErr := gate.SanitizeAndCheck(v.HookText, sanity.CheckOptions{Language: "uk-UA"})
		if hErr != nil {
			return v, hErr
		}
		cText, cErr := gate.SanitizeAndCheck(v.CaptionText, sanity.CheckOptions{Language: "uk-UA"})
		if cErr != nil {
			return v, cErr
		}
		v.HookText = h
		v.CaptionText = cText
		return v, nil
	}

	req := GenerateRequest{
		SourceID: "src_yt_demo_01",
		Prompt:   prompt,
		Vars: map[string]string{
			"language":        "uk-UA",
			"brand_name":      "TestBrand",
			"niche":           "tech",
			"persona_prompt":  "Direct",
			"cta_mode":        "bio_link",
			"cta_text":        "Лінк у профілі",
			"clip_transcript": "Сьогодні розберемо автоматизацію.",
		},
		MaxSelfCorrections: 2,
	}

	// First call: attempt 1 fails Sanity Gate, attempt 2 succeeds and writes cache.
	out, fromCache, err := CompleteJSON(context.Background(), cl, req, validate)
	if err != nil || fromCache || !sawCorrection.Load() {
		t.Fatalf("expected self-corrected non-cached pass, fromCache=%v sawCorr=%v err=%v", fromCache, sawCorrection.Load(), err)
	}
	if calls.Load() != 2 || !strings.Contains(out.CaptionText, "стабільну систему") {
		t.Fatalf("unexpected calls=%d out=%+v", calls.Load(), out)
	}

	// Second call: hits disk cache without HTTP request.
	out2, fromCache2, err2 := CompleteJSON(context.Background(), cl, req, validate)
	if err2 != nil || !fromCache2 || calls.Load() != 2 || out2.HookText != out.HookText {
		t.Fatalf("expected cache hit without HTTP call, calls=%d fromCache=%v err=%v", calls.Load(), fromCache2, err2)
	}

	// 3 consecutive failures -> CONTENT_REJECTED and no cache file created for src_bad.
	rejectAll = true
	req.SourceID = "src_bad_01"
	if _, _, err := CompleteJSON(context.Background(), cl, req, validate); !errors.Is(err, sanity.ErrContentRejected) {
		t.Fatalf("expected ErrContentRejected after retries, got %v", err)
	}
	entries, _ := os.ReadDir(filepath.Join(cache.RootDir, "src_bad_01", "llm"))
	if len(entries) != 0 {
		t.Fatalf("rejected LLM output must never be cached, found %v", entries)
	}
}
