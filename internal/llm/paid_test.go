package llm

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"farms/internal/config"
)

// The local server disappears: nothing leaves the computer until the owner has allowed the paid model.
func TestNoPaidModelWithoutPermission(t *testing.T) {
	var cloudRec, localRec recorded
	cloud := llmServer(t, &cloudRec, 200, `{"hook_text":"cloud"}`)
	defer cloud.Close()
	local := llmServer(t, &localRec, 200, `{"hook_text":"local"}`)
	path := filepath.Join(t.TempDir(), ".env")
	write := func(extra string) {
		text := "LLM_PROVIDER=gemini\nLLM_BASE_URL=" + cloud.URL + "\nLLM_API_KEY=k\nLLM_MODEL=m\nLLM_ROUTING_MODE=hybrid\nLOCAL_LLM_BASE_URL=" +
			local.URL + "/v1\nLOCAL_LLM_MODEL=q\n" + extra
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("")
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	c := NewClient(cfg, nil, nil)
	ask := func(ctx context.Context, id string) (string, error) {
		out, _, err := CompleteJSON[hookOut](ctx, c, GenerateRequest{Prompt: promptsFor(t, id)[id]}, nil)
		return out.HookText, err
	}
	if out, err := ask(context.Background(), "caption"); err != nil || out != "local" {
		t.Fatal(out, err)
	}
	local.Close()
	for name, ctx := range map[string]context.Context{"caption": context.Background(), "extract_clips": WithRoute(context.Background(), "local")} {
		if _, err := ask(ctx, name); err == nil || !strings.Contains(err.Error(), "платну модель") || len(cloudRec.reqs) != 0 {
			t.Fatalf("%s: платний запит без дозволу: %d, %v", name, len(cloudRec.reqs), err)
		}
	}
	// The permission is read again before every request, so it needs no restart and can be taken back.
	write("LLM_PAID_FALLBACK=true\n")
	if out, err := ask(context.Background(), "caption"); err != nil || out != "cloud" || len(cloudRec.reqs) != 1 {
		t.Fatal(out, err)
	}
	write("LLM_PAID_FALLBACK=false\n")
	if _, err := ask(context.Background(), "caption"); err == nil || len(cloudRec.reqs) != 1 {
		t.Fatal("відкликаний дозвіл діє", err)
	}
}

// Ollama runs a model with a cloud tag on its own servers although its address is this computer.
func TestOllamaCloudIsNotLocal(t *testing.T) {
	for model, local := range map[string]bool{"qwen3:8b": true, "llama3.2": true, "gpt-oss:120b-cloud": false, "kimi-k2.5:cloud": false, "cloud-writer:7b": true} {
		ep := config.LLMEndpoint{Provider: "ollama", BaseURL: "http://localhost:11434/v1", Model: model}
		if ep.IsLocal() != local {
			t.Errorf("%s: local=%t", model, ep.IsLocal())
		}
	}
}
