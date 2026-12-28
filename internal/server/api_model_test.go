package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"farms/internal/db"
)

func decode[T any](t *testing.T, raw string) (out T) {
	t.Helper()
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatal(err, raw)
	}
	return out
}

type optionsReply struct {
	Field   string `json:"field"`
	Options []struct {
		Value string `json:"value"`
		Note  string `json:"note"`
	} `json:"options"`
}

func (r optionsReply) values() (out []string) {
	for _, o := range r.Options {
		out = append(out, o.Value)
	}
	return out
}

// The owner picks a model from the list of the server before anything is saved.
func TestModelsAreListedBeforeSaving(t *testing.T) {
	s := connectFarm(t, "")
	var seen []string
	replies := map[string]string{
		"/api/v1/models": `{"models":[{"type":"llm","key":"qwen/qwen3.5-9b","loaded_instances":[{"id":"x"}]},{"type":"embedding","key":"nomic"},{"type":"llm","key":"gemma-4"}]}`,
		"/api/tags":      `{"models":[{"name":"qwen3:8b","size":5368709120},{"name":"kimi-k2.5:cloud","remote_host":"https://ollama.com"},{"name":"nomic-embed-text"}]}`,
		"/v1/models":     `{"data":[{"id":"models/gemini-3-flash"},{"id":"gemini-embedding-001"},{"id":"imagen-4"},{"id":"other/writer","pricing":{"prompt":"0.0000003","completion":"0.0000025"}}]}`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.Path+" "+keyOf(r))
		body, ok := replies[r.URL.Path]
		if !ok {
			w.WriteHeader(404)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	ask := func(check string, values map[string]string, want int) string {
		t.Helper()
		seen = nil
		return post(t, s, "/api/integrations/options", map[string]any{"check": check, "values": values}, want)
	}
	local := map[string]string{"LOCAL_LLM_BASE_URL": srv.URL + "/v1"}
	got := decode[optionsReply](t, ask("llm:local", local, 200))
	if got.Field != "LOCAL_LLM_MODEL" || !slices.Equal(got.values(), []string{"gemma-4", "qwen/qwen3.5-9b"}) || !strings.Contains(got.Options[1].Note, "пам’яті") {
		t.Fatalf("%+v", got)
	}
	delete(replies, "/api/v1/models") // an older LM Studio
	if got = decode[optionsReply](t, ask("llm:local", local, 200)); !slices.Contains(got.values(), "gemini-3-flash") {
		t.Fatalf("%+v", got)
	}
	got = decode[optionsReply](t, ask("llm", map[string]string{"LLM_PROVIDER": "ollama", "LLM_BASE_URL": srv.URL + "/v1"}, 200))
	if !slices.Equal(got.values(), []string{"kimi-k2.5:cloud", "qwen3:8b"}) || !strings.Contains(got.Options[0].Note, "хмарі") || !strings.Contains(got.Options[1].Note, "5.0 ГБ") {
		t.Fatalf("%+v", got)
	}
	cloud := map[string]string{"LLM_PROVIDER": "openai", "LLM_BASE_URL": srv.URL + "/v1"}
	if body := ask("llm", cloud, 400); !strings.Contains(body, "вставте ключ") || len(seen) != 0 {
		t.Fatal(body, seen)
	}
	cloud["LLM_API_KEY"] = marker
	got = decode[optionsReply](t, ask("llm", cloud, 200))
	if !slices.Equal(got.values(), []string{"gemini-3-flash", "other/writer"}) || got.Options[1].Note != "$0.3 / $2.5 за млн токенів" || seen[0] != "GET /v1/models "+marker {
		t.Fatalf("%+v %v", got, seen)
	}
	if value(t, s, "LLM_API_KEY") != "" || value(t, s, "LLM_PROVIDER") != "lmstudio" {
		t.Fatal("перегляд списку щось зберіг")
	}
	replies = nil
	srv.Close()
	if body := ask("llm:local", local, 422); !strings.Contains(body, "Запустіть його сервер") {
		t.Fatal(body)
	}
	ask("telegram", nil, 400)
}

// The trial of a paid model needs a consent, the limits are checked and the price belongs to one model.
func TestPaidModelIsAskedForAndLimited(t *testing.T) {
	s := connectFarm(t, "LLM_PROVIDER=openai\nLLM_BASE_URL=https://paid.example.com/v1\nLLM_API_KEY=k1\n")
	view := func() spendingView {
		t.Helper()
		return decode[spendingView](t, do(t, s.Handler(), "GET", "/api/llm/spending", nil, nil).Body.String())
	}
	if body := post(t, s, "/api/llm/test", map[string]any{"target": "primary"}, 409); !strings.Contains(body, `"paid":true`) {
		t.Fatal(body)
	}
	if v := view(); !v.Paid || v.Daily != 500000 || v.Priced || v.Trial.Micro != nil || v.Cap != nil {
		t.Fatalf("%+v", v)
	}
	for name, bad := range map[string]map[string]string{"number": {"LLM_DAILY_TOKEN_LIMIT": "багато"}, "comma": {"LLM_INPUT_USD_PER_MILLION": "0,3"}, "no price": {"LLM_MONTHLY_CAP_USD": "10"}} {
		if body := save(t, s, "llm:limits", bad, 400); strings.Contains(body, "LLM_") {
			t.Fatal(name, body)
		}
	}
	save(t, s, "llm:limits", map[string]string{"LLM_INPUT_USD_PER_MILLION": "0.3", "LLM_OUTPUT_USD_PER_MILLION": "2.5", "LLM_MONTHLY_CAP_USD": "10", "LLM_DAILY_TOKEN_LIMIT": "1000"}, 200)
	if value(t, s, "LLM_PRICED_MODEL") != "test-model" {
		t.Fatal("ціну не прив’язано до моделі")
	}
	id, err := s.opts.Store.ReserveTokens(context.Background(), time.Now(), "job", 700, 1000, 1000)
	if err != nil {
		t.Fatal(err)
	}
	tokens, micro := int64(600), int64(1500)
	if err := s.opts.Store.RecordUsage(context.Background(), db.Usage{At: time.Now(), Model: "test-model", Micro: &micro, Success: true, Reservation: id, BilledTokens: &tokens}); err != nil {
		t.Fatal(err)
	}
	v := view()
	if v.Day != 600 || v.Month != 1500 || v.Cap == nil || *v.Cap != 10_000_000 || !v.Priced || v.Trial.Micro == nil || *v.Trial.Micro != 5440 {
		t.Fatalf("%+v", v)
	}
	// Another model has another price: the old one is not counted for it.
	if err := configSave(s, map[string]string{"LLM_MODEL": "new-model"}); err != nil {
		t.Fatal(err)
	}
	if v = view(); v.Priced || v.PricedAs != "test-model" || v.Trial.Micro != nil {
		t.Fatalf("%+v", v)
	}
}

// The local server is gone: the permission can be changed without it, everything else still asks it.
func TestPermissionNeedsNoLocalServer(t *testing.T) {
	var mu sync.Mutex
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		asked++
		w.WriteHeader(503)
	}))
	defer srv.Close()
	s := connectFarm(t, "LLM_PROVIDER=gemini\nLLM_API_KEY=k1\nLLM_ROUTING_MODE=hybrid\nLOCAL_LLM_MODEL=q\nLOCAL_LLM_BASE_URL="+srv.URL+"/v1\n")
	save(t, s, "llm:local", map[string]string{"LLM_PAID_FALLBACK": "true"}, 200)
	if cfg, _ := s.loadConfig(); !cfg.PaidFallback() || asked != 0 {
		t.Fatal("дозвіл не збережено або сервер запитано", asked)
	}
	save(t, s, "llm:local", map[string]string{"LLM_PAID_FALLBACK": "yes"}, 400)
	save(t, s, "llm:local", map[string]string{"LOCAL_LLM_MODEL": "other"}, 422)
}
