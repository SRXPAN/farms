package llm

import (
	"context"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/migrations"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestLedgerUsageBudgetAndModelScopedCache(t *testing.T) {
	ctx := context.Background()
	store, err := db.Open(filepath.Join(t.TempDir(), "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.MigrateFS(ctx, migrations.FS); err != nil {
		t.Fatal(err)
	}

	calls := 0
	hc := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		body := `{"choices":[{"message":{"content":"{\"ok\":true}"}}],"usage":{"prompt_tokens":100000,"completion_tokens":50000}}`
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(body)),
		}, nil
	})}

	prompt := LoadedPrompt{ID: "extract_clips", SHA256: "abc", Raw: "Test {{x}} {{correction_feedback}}", Placeholders: []string{"x", "correction_feedback"}}
	cache := NewCache(filepath.Join(t.TempDir(), "cache"))

	cfg := config.Config{
		LLMProvider: "openai",
		LLMBaseURL:  "https://api.example.com/v1",
		LLMAPIKey:   "sk-test-1234",
		LLMModel:    "model-a",
		Extras: map[string]string{
			"LLM_PRICED_MODEL":           "model-a",
			"LLM_INPUT_USD_PER_MILLION":  "1.0",
			"LLM_OUTPUT_USD_PER_MILLION": "2.0",
			"LLM_MONTHLY_CAP_USD":        "0.15", // 100k*$1/M + 50k*$2/M = $0.20 > $0.15 after first call
		},
	}

	type resp struct {
		OK bool `json:"ok"`
	}
	clientA := NewClient(cfg, cache, nil).WithLedger(store)
	clientA.httpClient = hc
	out, hit, err := CompleteJSON[resp](ctx, clientA, GenerateRequest{
		SourceID: "src_1", Prompt: prompt, Vars: map[string]string{"x": "hello"},
	}, nil)
	if err != nil || hit || !out.OK || calls != 1 {
		t.Fatalf("first call: out=%+v hit=%v calls=%d err=%v", out, hit, calls, err)
	}

	// Verify usage was recorded ($0.20 = 200_000 micro-USD).
	econ, err := store.Economics(ctx, time.Now().UTC().Format("2006-01"), time.Now())
	if err != nil || econ.Calls != 1 || econ.API != 200_000 {
		t.Fatalf("usage ledger mismatch: %+v err=%v", econ, err)
	}

	// Second distinct prompt must be blocked by LLM_MONTHLY_CAP_USD ($0.20 >= $0.15).
	if _, _, err := CompleteJSON[resp](ctx, clientA, GenerateRequest{
		SourceID: "src_2", Prompt: prompt, Vars: map[string]string{"x": "world"},
	}, nil); err == nil {
		t.Fatal("expected budget cap to block second call")
	}

	// Switching model must NOT hit model-a's disk cache entry.
	cfgB := cfg
	cfgB.LLMModel = "model-b"
	cfgB.Extras = map[string]string{} // disable cap for model-b check
	clientB := NewClient(cfgB, cache, nil)
	clientB.httpClient = hc
	_, hitB, err := CompleteJSON[resp](ctx, clientB, GenerateRequest{
		SourceID: "src_1", Prompt: prompt, Vars: map[string]string{"x": "hello"},
	}, nil)
	if err != nil || hitB || calls != 2 {
		t.Fatalf("model-b must miss model-a cache: hit=%v calls=%d err=%v", hitB, calls, err)
	}
}
