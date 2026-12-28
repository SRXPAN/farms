package doctor

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"farms/internal/config"
)

func TestCheckLLMPerProvider(t *testing.T) {
	type call struct{ url, bearer string }
	cases := []struct {
		name   string
		cfg    config.Config
		code   int
		netErr error
		status Status
		wantIn string
		wantTo string
	}{
		{"gemini no key", config.Config{LLMProvider: "gemini", LLMBaseURL: "https://g/v1beta/openai/"}, 200, nil, StatusFAIL, "LLM_API_KEY", ""},
		{"gemini ok", config.Config{LLMProvider: "gemini", LLMBaseURL: "https://g/v1beta/openai/", LLMAPIKey: "AIza", LLMModel: "gemini-2.5-flash"}, 200, nil, StatusOK, "без GPU_LOCK", "https://g/v1beta/openai/models"},
		{"gemini bad key", config.Config{LLMProvider: "gemini", LLMBaseURL: "https://g/v1beta/openai", LLMAPIKey: "bad"}, 401, nil, StatusFAIL, "відхилив", ""},
		{"gemini offline", config.Config{LLMProvider: "gemini", LLMBaseURL: "https://g/v1beta/openai", LLMAPIKey: "k"}, 0, errors.New("dial tcp: no route"), StatusWARN, "недоступний", ""},
		{"lmstudio up", config.Config{LLMProvider: "lmstudio", LLMBaseURL: "http://localhost:1234/v1", LLMModel: "qwen"}, 200, nil, StatusOK, "LM Studio", "http://localhost:1234/v1/models"},
		{"lmstudio down", config.Config{LLMProvider: "lmstudio", LLMBaseURL: "http://localhost:1234/v1"}, 0, errors.New("refused"), StatusWARN, "Start Server", ""},
		{"ollama optional", config.Config{LLMProvider: "ollama", LLMBaseURL: "http://localhost:11434/v1"}, 0, errors.New("refused"), StatusWARN, "опціональна", "http://localhost:11434/api/tags"},
	}
	for _, tc := range cases {
		var got []call
		deps := Deps{HTTPGetAuth: func(_ context.Context, url, bearer string) (int, error) {
			got = append(got, call{url, bearer})
			return tc.code, tc.netErr
		}}
		chk := checkLLM(context.Background(), deps, tc.cfg)
		if chk.Status != tc.status || !strings.Contains(chk.Detail, tc.wantIn) {
			t.Errorf("%s: status=%s detail=%q", tc.name, chk.Status, chk.Detail)
		}
		if tc.wantTo != "" && (len(got) != 1 || got[0].url != tc.wantTo) {
			t.Errorf("%s: probed %+v, want %s", tc.name, got, tc.wantTo)
		}
		if tc.cfg.LLMProvider == "gemini" && len(got) == 1 && got[0].bearer != tc.cfg.LLMAPIKey {
			t.Errorf("%s: gemini probe must send the API key as Bearer", tc.name)
		}
	}
}

func TestCheckLLMsHybridShowsBothEndpoints(t *testing.T) {
	cfg := config.Config{LLMProvider: "gemini", LLMBaseURL: "https://g/v1beta/openai/", LLMAPIKey: "AIza", LLMModel: "gemini-2.5-flash",
		LLMRoutingMode: "hybrid", LocalLLMBaseURL: "http://127.0.0.1:1234/v1", LocalLLMModel: "qwen/qwen3.5-9b"}
	probed := map[string]string{}
	deps := Deps{HTTPGetAuth: func(_ context.Context, url, bearer string) (int, error) {
		probed[url] = bearer
		if strings.Contains(url, "127.0.0.1") {
			return 0, errors.New("connection refused")
		}
		return 200, nil
	}}
	checks := checkLLMs(context.Background(), deps, cfg)
	if len(checks) != 2 || checks[0].Name != "llm" || checks[0].Status != StatusOK || checks[1].Name != "llm:local" {
		t.Fatalf("hybrid must report cloud + local: %+v", checks)
	}
	if checks[1].Status != StatusWARN || !strings.Contains(checks[1].Detail, "fallback") {
		t.Errorf("dead LM Studio in hybrid is a WARN that mentions the cloud fallback: %+v", checks[1])
	}
	if probed["http://127.0.0.1:1234/v1/models"] != "" || probed["https://g/v1beta/openai/models"] != "AIza" {
		t.Errorf("cloud key must go only to the cloud probe: %v", probed)
	}
	single := cfg
	single.LLMRoutingMode = "single"
	if n := len(checkLLMs(context.Background(), deps, single)); n != 1 {
		t.Errorf("single mode reports one LLM check, got %d", n)
	}
}

// A diagnosis runs by itself many times a day: it may read the list of models and must never order a paid answer.
func TestDoctorNeverOrdersACompletion(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.Path)
	}))
	defer srv.Close()
	cfg := config.Config{LLMProvider: "gemini", LLMBaseURL: srv.URL + "/v1", LLMAPIKey: "AIza", LLMModel: "gemini-2.5-flash"}
	if chk := checkLLM(context.Background(), DefaultDepsForRoot(t.TempDir()), cfg); chk.Status != StatusOK || !strings.Contains(chk.Detail, "пробна генерація") {
		t.Fatalf("%+v", chk)
	}
	if !slices.Equal(asked, []string{"GET /v1/models"}) {
		t.Fatal("зайві запити", asked)
	}
}
