package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func baseValidConfig() Config {
	return Config{
		HardwareDevice: "auto", LLMModel: "gemini-2.5-flash", DiskMinFreeGB: 15,
		JitterMinMinutes: -15, JitterMaxMinutes: 25, HTTPAddr: "127.0.0.1:8080",
		IngestMaxHeight: 1080, IngestMaxSourceMinutes: 45, FFMPEGEncoder: "auto",
	}
}

func TestLoadAppliesProviderDefaultBaseURL(t *testing.T) {
	cases := map[string]string{
		"gemini":   "https://generativelanguage.googleapis.com/v1beta/openai/",
		"lmstudio": "http://localhost:1234/v1",
		"ollama":   "http://localhost:11434/v1",
	}
	for provider, want := range cases {
		dir := t.TempDir()
		env := filepath.Join(dir, ".env")
		content := "LLM_PROVIDER=" + provider + "\nLLM_BASE_URL=\nLLM_MODEL=m\n"
		if err := os.WriteFile(env, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("LLM_BASE_URL", "")
		cfg, err := Load(env)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.LLMBaseURL != want {
			t.Errorf("%s: LLMBaseURL=%q want %q", provider, cfg.LLMBaseURL, want)
		}
	}
}

func TestValidateLLMProviders(t *testing.T) {
	gem := baseValidConfig()
	gem.LLMProvider, gem.LLMBaseURL = ProviderGemini, DefaultLLMBaseURL(ProviderGemini)
	if errs := gem.validateLLM(); len(errs) != 1 || !strings.Contains(errs[0].Error(), "LLM_API_KEY") {
		t.Fatalf("gemini without key must fail on LLM_API_KEY, got %v", errs)
	}
	gem.LLMAPIKey = "AIza-test"
	if errs := gem.validateLLM(); len(errs) != 0 {
		t.Fatalf("gemini with key must be valid, got %v", errs)
	}

	lms := baseValidConfig()
	lms.LLMProvider, lms.LLMBaseURL = ProviderLMStudio, DefaultLLMBaseURL(ProviderLMStudio)
	if errs := lms.validateLLM(); len(errs) != 0 {
		t.Fatalf("lmstudio must not require a key, got %v", errs)
	}

	bad := baseValidConfig()
	bad.LLMProvider, bad.LLMBaseURL = "vertex", "https://x"
	if errs := bad.validateLLM(); len(errs) == 0 || !strings.Contains(errs[0].Error(), "gemini, lmstudio, openai, ollama") {
		t.Fatalf("unknown provider must list accepted values, got %v", errs)
	}
}

func TestLLMIsLocalAndJSONMode(t *testing.T) {
	cases := []struct {
		provider, url string
		local, json   bool
	}{
		{ProviderGemini, "https://generativelanguage.googleapis.com/v1beta/openai/", false, true},
		{ProviderOpenAI, "https://api.openai.com/v1", false, true},
		{ProviderOpenAI, "http://127.0.0.1:8000/v1", true, true},
		{ProviderLMStudio, "http://localhost:1234/v1", true, false},
		{ProviderLMStudio, "http://192.168.1.20:1234/v1", false, false},
		{ProviderOllama, "http://[::1]:11434/v1", true, true},
	}
	for _, tc := range cases {
		c := Config{LLMProvider: tc.provider, LLMBaseURL: tc.url}
		if c.LLMIsLocal() != tc.local || c.LLMSupportsJSONMode() != tc.json {
			t.Errorf("%s %s: local=%v json=%v, want %v %v", tc.provider, tc.url, c.LLMIsLocal(), c.LLMSupportsJSONMode(), tc.local, tc.json)
		}
	}
}

func TestHybridRoutingConfig(t *testing.T) {
	dir := t.TempDir()
	env := filepath.Join(dir, ".env")
	content := "LLM_PROVIDER=gemini\nLLM_API_KEY=AIza\nLLM_MODEL=gemini-2.5-flash\nLLM_ROUTING_MODE=hybrid\nLOCAL_LLM_MODEL=qwen/qwen3.5-9b\n"
	if err := os.WriteFile(env, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"LLM_BASE_URL", "LLM_ROUTING_MODE", "LOCAL_LLM_BASE_URL", "LOCAL_LLM_MODEL"} {
		t.Setenv(k, "")
		_ = os.Unsetenv(k)
	}
	cfg, err := Load(env)
	if err != nil {
		t.Fatal(err)
	}
	local, ok := cfg.LocalLLM()
	if !ok || local.BaseURL != "http://localhost:1234/v1" || local.Model != "qwen/qwen3.5-9b" || !local.IsLocal() || local.Role != RoleLocal {
		t.Fatalf("hybrid local endpoint wrong: %+v ok=%v", local, ok)
	}
	if errs := cfg.validateLLM(); len(errs) != 0 {
		t.Fatalf("valid hybrid config rejected: %v", errs)
	}
	if cfg.Redacted()["LOCAL_LLM_MODEL"] != "qwen/qwen3.5-9b" {
		t.Error("routing keys must appear in Redacted()")
	}

	single := baseValidConfig()
	single.LLMProvider, single.LLMBaseURL, single.LLMAPIKey = ProviderGemini, DefaultLLMBaseURL(ProviderGemini), "k"
	if _, ok := single.LocalLLM(); ok {
		t.Error("single mode (default) must not expose a local endpoint")
	}

	bad := cfg
	bad.LocalLLMModel = ""
	if errs := bad.validateRouting(); len(errs) != 1 || !strings.Contains(errs[0].Error(), "LOCAL_LLM_MODEL") {
		t.Errorf("hybrid without LOCAL_LLM_MODEL must fail: %v", errs)
	}
	localPrimary := cfg
	localPrimary.LLMProvider, localPrimary.LLMBaseURL = ProviderLMStudio, "http://127.0.0.1:1234/v1"
	if errs := localPrimary.validateRouting(); len(errs) == 0 {
		t.Error("hybrid with a local LLM_PROVIDER must fail (cloud primary required)")
	}
	wrong := cfg
	wrong.LLMRoutingMode = "auto"
	if errs := wrong.validateRouting(); len(errs) != 1 {
		t.Errorf("unknown routing mode must fail: %v", errs)
	}
}
