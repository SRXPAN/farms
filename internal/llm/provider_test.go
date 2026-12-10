package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"farms/internal/config"
)

type capturedReq struct {
	body map[string]any
	auth string
}

func fakeChatServer(t *testing.T, reject400JSONMode bool, seen *[]capturedReq) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		*seen = append(*seen, capturedReq{body: body, auth: r.Header.Get("Authorization")})
		if _, has := body["response_format"]; has && reject400JSONMode {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"'response_format.type' must be 'json_schema'"}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"ok\": true}"}}]}`))
	}))
}

func TestLMStudioOmitsJSONModeAndKeepAlive(t *testing.T) {
	var seen []capturedReq
	srv := fakeChatServer(t, false, &seen)
	defer srv.Close()
	c := NewClient(config.Config{LLMProvider: "lmstudio", LLMBaseURL: srv.URL + "/v1", LLMModel: "qwen"}, nil, nil)
	if _, err := c.TestCompletion(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	if _, has := seen[0].body["response_format"]; has {
		t.Error("lmstudio must not receive response_format=json_object")
	}
	if _, has := seen[0].body["keep_alive"]; has {
		t.Error("keep_alive is Ollama-only and must never be sent in chat completions")
	}
}

func TestGeminiUsesBearerAndFallsBackWhenJSONModeRejected(t *testing.T) {
	var seen []capturedReq
	srv := fakeChatServer(t, true, &seen)
	defer srv.Close()
	c := NewClient(config.Config{LLMProvider: "gemini", LLMBaseURL: srv.URL + "/v1beta/openai/", LLMModel: "gemini-2.5-flash", LLMAPIKey: "AIza-k"}, nil, nil)
	res, err := c.TestCompletion(context.Background(), "")
	if err != nil {
		t.Fatalf("must retry without response_format after HTTP 400: %v", err)
	}
	if len(seen) != 2 || seen[0].auth != "Bearer AIza-k" {
		t.Fatalf("want 2 requests with Bearer auth, got %+v", seen)
	}
	if _, has := seen[1].body["response_format"]; has {
		t.Error("retry must drop response_format")
	}
	if res.Local {
		t.Error("gemini is a cloud provider")
	}
}

func TestGPULockOnlyForLocalProviders(t *testing.T) {
	var seen []capturedReq
	srv := fakeChatServer(t, false, &seen) // httptest listens on 127.0.0.1 => local
	defer srv.Close()
	var acquired atomic.Int32
	lock := func(context.Context) (func(), error) { acquired.Add(1); return func() {}, nil }

	local := NewClient(config.Config{LLMProvider: "lmstudio", LLMBaseURL: srv.URL + "/v1", LLMModel: "m"}, nil, nil).WithGPULock(lock)
	if _, err := local.TestCompletion(context.Background(), ""); err != nil || acquired.Load() != 1 {
		t.Fatalf("local provider must take GPU_LOCK once: acquired=%d err=%v", acquired.Load(), err)
	}
	cloud := NewClient(config.Config{LLMProvider: "gemini", LLMBaseURL: srv.URL + "/v1", LLMModel: "m", LLMAPIKey: "k"}, nil, nil).WithGPULock(lock)
	if _, err := cloud.TestCompletion(context.Background(), ""); err != nil || acquired.Load() != 1 {
		t.Fatalf("cloud provider must never take GPU_LOCK: acquired=%d err=%v", acquired.Load(), err)
	}
}
