package llm

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"farms/internal/config"
)

func TestLocalEndpointReleasesGPULockDuringRetryWait(t *testing.T) {
	ctx := context.Background()
	var held atomic.Bool
	var attempts atomic.Int32
	var sleepSawUnlocked atomic.Bool

	cfg := config.Config{
		LLMProvider: config.ProviderLMStudio,
		LLMBaseURL:  "http://127.0.0.1:1234/v1",
		LLMModel:    "local-qwen",
	}
	client := NewClient(cfg, nil, nil)
	client.gpuAcquire = func(context.Context) (func(), error) {
		if !held.CompareAndSwap(false, true) {
			t.Fatal("GPU_LOCK acquired concurrently")
		}
		return func() { held.Store(false) }, nil
	}
	client.sleep = func(_ context.Context, _ time.Duration) error {
		if !held.Load() {
			sleepSawUnlocked.Store(true)
		}
		return nil
	}
	client.httpClient = &http.Client{Transport: roundTripFunc(func(_ *http.Request) (*http.Response, error) {
		if !held.Load() {
			t.Error("expected GPU_LOCK to be held during HTTP request")
		}
		if attempts.Add(1) == 1 {
			return &http.Response{
				StatusCode: http.StatusTooManyRequests,
				Header:     http.Header{"Retry-After": []string{"1"}},
				Body:       io.NopCloser(strings.NewReader("busy")),
			}, nil
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"choices":[{"message":{"content":"{\"ok\":true}"}}]}`)),
		}, nil
	})}

	prompt := LoadedPrompt{ID: "caption", SHA256: "abc", Raw: "{{x}} {{correction_feedback}}", Placeholders: []string{"x", "correction_feedback"}}
	type resp struct{ OK bool }
	out, _, err := CompleteJSON[resp](ctx, client, GenerateRequest{
		SourceID: "s1", Prompt: prompt, Vars: map[string]string{"x": "hi"},
	}, nil)
	if err != nil || !out.OK || attempts.Load() != 2 {
		t.Fatalf("unexpected retry outcome: out=%+v attempts=%d err=%v", out, attempts.Load(), err)
	}
	if !sleepSawUnlocked.Load() {
		t.Fatal("expected GPU_LOCK to be released during rate-limit retry sleep")
	}
}
