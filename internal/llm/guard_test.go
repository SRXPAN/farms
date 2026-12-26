package llm

import (
	"context"
	"errors"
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

type shieldFarm struct {
	*Client
	store *db.Store
	calls int
	now   time.Time
	reply func(call int) (int, string)
}

const okReply = `{"choices":[{"finish_reason":"stop","message":{"content":"{\"ok\":true}"}}],"usage":{"prompt_tokens":100,"completion_tokens":20,"total_tokens":150}}`
const badJSON = `{"choices":[{"message":{"content":"not json"}}],"usage":{"prompt_tokens":100,"completion_tokens":20}}`

func newShieldFarm(t *testing.T, env map[string]string) *shieldFarm {
	t.Helper()
	store, err := db.Open(filepath.Join(t.TempDir(), "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	if err := store.MigrateFS(context.Background(), migrations.FS); err != nil {
		t.Fatal(err)
	}
	f := &shieldFarm{store: store, now: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC),
		reply: func(int) (int, string) { return 200, okReply }}
	f.Client = NewClient(config.Config{LLMProvider: "openai", LLMBaseURL: "https://api.example.com/v1", LLMAPIKey: "k",
		LLMModel: "m", Extras: env}, nil, nil).WithLedger(store)
	f.Client.now = func() time.Time { return f.now }
	f.Client.sleep = func(context.Context, time.Duration) error { return nil }
	f.Client.httpClient = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		f.calls++
		status, body := f.reply(f.calls)
		if status == 0 {
			return nil, errors.New(body)
		}
		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	return f
}

func (f *shieldFarm) ask(src string) error {
	_, _, err := CompleteJSON[struct {
		OK bool `json:"ok"`
	}](context.Background(), f.Client, GenerateRequest{SourceID: src,
		Prompt: LoadedPrompt{ID: "extract_clips", SHA256: "a", Raw: "Test {{correction_feedback}}", Placeholders: []string{"correction_feedback"}}}, nil)
	return err
}

func (f *shieldFarm) booked(t *testing.T) (n int64) {
	t.Helper()
	if err := f.store.Writer().QueryRow("SELECT coalesce(sum(tokens),0) FROM llm_reservations").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestCircuitStopsPaidCallsAndRecovers(t *testing.T) {
	f := newShieldFarm(t, map[string]string{"LLM_BREAKER_FAILURES": "2"})
	f.reply = func(int) (int, string) { return 200, badJSON }
	for _, src := range []string{"a", "b"} {
		if err := f.ask(src); err == nil || db.LLMPaused(err) {
			t.Fatal(err)
		}
	}
	if f.calls != 6 { // two jobs, each with two self-corrections
		t.Fatal(f.calls)
	}
	if err := f.ask("c"); !errors.Is(err, db.ErrCircuitOpen) || !db.LLMPaused(err) || f.calls != 6 {
		t.Fatal("open circuit reached the provider", err, f.calls)
	}
	// After the pause one probe job passes, corrections included. Its failure opens the circuit again.
	f.now = f.now.Add(16 * time.Minute)
	if err := f.ask("d"); err == nil || db.LLMPaused(err) || f.calls != 9 {
		t.Fatal(err, f.calls)
	}
	if err := f.ask("e"); !errors.Is(err, db.ErrCircuitOpen) {
		t.Fatal(err)
	}
	// The owner's manual test is allowed during the pause, and a good answer ends it.
	f.reply = func(int) (int, string) { return 200, okReply }
	if _, err := f.TestCompletion(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	if err := f.ask("f"); err != nil {
		t.Fatal(err)
	}
}

func TestTokenBudgets(t *testing.T) {
	f := newShieldFarm(t, map[string]string{"LLM_MAX_OUTPUT_TOKENS": "1000", "LLM_VIDEO_TOKEN_LIMIT": "1300", "LLM_DAILY_TOKEN_LIMIT": "1500"})
	if err := f.ask("a"); err != nil || f.booked(t) != 150 {
		t.Fatal("reservation must settle to billed tokens", err, f.booked(t))
	}
	// A timeout may still be billed: the full reservation stays and the next attempt is refused.
	f.reply = func(int) (int, string) { return 0, "timeout" }
	if err := f.ask("b"); !errors.Is(err, db.ErrDailyTokens) && !errors.Is(err, db.ErrVideoTokens) || f.calls != 2 {
		t.Fatal(err, f.calls)
	}
	f.reply = func(int) (int, string) { return 200, okReply }
	if err := f.ask("c"); !errors.Is(err, db.ErrDailyTokens) || f.calls != 2 {
		t.Fatal(err, f.calls)
	}
	f.now = f.now.Add(24 * time.Hour)
	if err := f.ask("b"); err != nil {
		t.Fatal("budgets must renew every UTC day", err)
	}

	z := newShieldFarm(t, map[string]string{"LLM_DAILY_TOKEN_LIMIT": "0"})
	if err := z.ask("a"); !errors.Is(err, db.ErrDailyTokens) || z.calls != 0 {
		t.Fatal(err, z.calls)
	}
	bad := newShieldFarm(t, map[string]string{"LLM_DAILY_TOKEN_LIMIT": "lots"})
	if err := bad.ask("a"); err == nil || bad.calls != 0 {
		t.Fatal("a broken limit must fail closed")
	}
}

func TestErrorsAndTruncationReturnTheReservation(t *testing.T) {
	f := newShieldFarm(t, nil)
	f.reply = func(int) (int, string) { return 429, "slow down" }
	if err := f.ask("a"); err == nil || f.calls != 4 || f.booked(t) != 0 {
		t.Fatal(err, f.calls, f.booked(t))
	}
	f.reply = func(int) (int, string) { return 200, strings.Replace(okReply, `"stop"`, `"length"`, 1) }
	if err := f.ask("b"); err == nil || f.calls != 5 {
		t.Fatal("a truncated answer must not be retried", err, f.calls)
	}
}
