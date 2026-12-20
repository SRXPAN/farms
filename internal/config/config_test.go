package config

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestParseDotenv(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    map[string]string
		wantErr bool
	}{
		{
			name: "valid comments quotes and export",
			input: `
# full line comment
HARDWARE_DEVICE=cuda
export LLM_PROVIDER="ollama"
LLM_MODEL='qwen2.5:14b'
EMPTY_VAL=
INLINE=value # trailing comment
QUOTED_HASH="abc # keep"
`,
			want: map[string]string{
				"HARDWARE_DEVICE": "cuda",
				"LLM_PROVIDER":    "ollama",
				"LLM_MODEL":       "qwen2.5:14b",
				"EMPTY_VAL":       "",
				"INLINE":          "value",
				"QUOTED_HASH":     "abc # keep",
			},
		},
		{
			name:    "malformed missing equals",
			input:   "JUST_A_KEY\n",
			wantErr: true,
		},
		{
			name:    "unclosed quote",
			input:   "KEY=\"unclosed\n",
			wantErr: true,
		},
		{
			name:    "trailing garbage after quote",
			input:   "KEY=\"ok\" extra\n",
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseDotenv(strings.NewReader(tc.input))
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("len=%d, want %d (%v)", len(got), len(tc.want), got)
			}
			for k, v := range tc.want {
				if got[k] != v {
					t.Errorf("key %s = %q, want %q", k, got[k], v)
				}
			}
		})
	}
}

func TestLoadEnvOverrideAndExtras(t *testing.T) {
	missingPath := filepath.Join(t.TempDir(), "missing.env")
	if _, err := Load(missingPath); !errors.Is(err, ErrEnvMissing) {
		t.Fatalf("expected ErrEnvMissing, got %v", err)
	}

	dir := t.TempDir()
	envPath := filepath.Join(dir, ".env")
	content := strings.Join([]string{
		"HARDWARE_DEVICE=cuda",
		"LLM_PROVIDER=ollama",
		"LLM_BASE_URL=http://localhost:11434/v1",
		"LLM_MODEL=qwen2.5:7b",
		"DISK_MIN_FREE_GB=15",
		"JITTER_MIN_MINUTES=-15",
		"JITTER_MAX_MINUTES=25",
		"HTTP_ADDR=127.0.0.1:8080",
		"PROXY_MOBILE_1_URL=socks5://user:pass_file@1.2.3.4:1080",
		"CUSTOM_EXTRA=from_file",
		"SHORT_SECRET=123",
		"MY_PROXY_REF=socks5://custom:ref@9.9.9.9:1080",
	}, "\n")
	if err := os.WriteFile(envPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("HARDWARE_DEVICE", "cpu")
	t.Setenv("DISK_MIN_FREE_GB", "20")
	t.Setenv("CUSTOM_EXTRA", "from_env")
	t.Setenv("PROXY_MOBILE_2_URL", "http://u2:p2@5.6.7.8:8080")

	cfg, err := Load(envPath)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if cfg.HardwareDevice != "cpu" {
		t.Errorf("HardwareDevice=%q, want cpu", cfg.HardwareDevice)
	}
	if cfg.DiskMinFreeGB != 20 {
		t.Errorf("DiskMinFreeGB=%d, want 20", cfg.DiskMinFreeGB)
	}
	if errs := cfg.Validate(); len(errs) != 0 {
		t.Errorf("unexpected validation errors: %v", errs)
	}
	if cfg.IngestMaxHeight != 1080 || cfg.IngestMaxSourceMinutes != 45 || cfg.FFMPEGEncoder != "auto" {
		t.Errorf("unexpected Phase 2 defaults: height=%d mins=%d enc=%q", cfg.IngestMaxHeight, cfg.IngestMaxSourceMinutes, cfg.FFMPEGEncoder)
	}

	if got, ok := cfg.LookupSecret("PROXY_MOBILE_1_URL"); !ok || got != "socks5://user:pass_file@1.2.3.4:1080" {
		t.Errorf("LookupSecret(PROXY_MOBILE_1_URL) = %q, %v", got, ok)
	}
	if got, ok := cfg.LookupSecret("CUSTOM_EXTRA"); !ok || got != "from_env" {
		t.Errorf("LookupSecret(CUSTOM_EXTRA) = %q, %v, want from_env", got, ok)
	}
	if got, ok := cfg.LookupSecret("PROXY_MOBILE_2_URL"); !ok || got != "http://u2:p2@5.6.7.8:8080" {
		t.Errorf("LookupSecret(PROXY_MOBILE_2_URL) = %q, %v", got, ok)
	}
	if _, ok := cfg.LookupSecret("MISSING_REF"); ok {
		t.Errorf("expected MISSING_REF to be absent")
	}

	secrets := cfg.SecretValues("MY_PROXY_REF")
	for _, want := range []string{
		"socks5://user:pass_file@1.2.3.4:1080",
		"http://u2:p2@5.6.7.8:8080",
		"socks5://custom:ref@9.9.9.9:1080",
	} {
		if !slices.Contains(secrets, want) {
			t.Errorf("SecretValues missing %q", want)
		}
	}
	for _, forbid := range []string{"from_env", "123"} {
		if slices.Contains(secrets, forbid) {
			t.Errorf("SecretValues should not include %q", forbid)
		}
	}
}

func TestValidateRules(t *testing.T) {
	valid := Config{
		HardwareDevice:   "cuda",
		LLMProvider:      "ollama",
		LLMBaseURL:       "http://localhost:11434/v1",
		LLMModel:         "qwen2.5:14b",
		DiskMinFreeGB:    15,
		JitterMinMinutes: -15,
		JitterMaxMinutes: 25,
		HTTPAddr:         "127.0.0.1:8080",
	}

	tests := []struct {
		name   string
		mutate func(*Config)
	}{
		{"bad allocator mode", func(c *Config) { c.AllocatorMode = "other" }},
		{"bad hardware device", func(c *Config) { c.HardwareDevice = "tpu" }},
		{"bad llm provider", func(c *Config) { c.LLMProvider = "anthropic" }},
		{"openai without key", func(c *Config) { c.LLMProvider = "openai"; c.LLMAPIKey = "" }},
		{"bad url", func(c *Config) { c.LLMBaseURL = "ftp://bad" }},
		{"empty model", func(c *Config) { c.LLMModel = "" }},
		{"non-positive disk", func(c *Config) { c.DiskMinFreeGB = 0 }},
		{"jitter min positive", func(c *Config) { c.JitterMinMinutes = 5 }},
		{"jitter max negative", func(c *Config) { c.JitterMaxMinutes = -1 }},
		{"jitter min equal max", func(c *Config) { c.JitterMinMinutes = 0; c.JitterMaxMinutes = 0 }},
		{"bad http addr", func(c *Config) { c.HTTPAddr = "not-an-addr" }},
		{"bad http port", func(c *Config) { c.HTTPAddr = "127.0.0.1:99999" }},
		{"bad ingest height", func(c *Config) { c.IngestMaxHeight = 80 }},
		{"bad ingest duration", func(c *Config) { c.IngestMaxSourceMinutes = 500 }},
		{"bad ffmpeg encoder", func(c *Config) { c.FFMPEGEncoder = "vp9" }},
	}

	if errs := valid.Validate(); len(errs) != 0 {
		t.Fatalf("baseline config should be valid, got %v", errs)
	}

	autoCfg := valid
	autoCfg.HardwareDevice = "auto"
	if errs := autoCfg.Validate(); len(errs) != 0 {
		t.Fatalf("HARDWARE_DEVICE=auto should be valid, got %v", errs)
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := valid
			tc.mutate(&c)
			if errs := c.Validate(); len(errs) == 0 {
				t.Fatalf("expected validation error for %s", tc.name)
			}
		})
	}
}

func TestRedacted(t *testing.T) {
	cfg := Config{
		LLMAPIKey:        "sk-secret-123456",
		TelegramBotToken: "123:long-dummy-secret",
		Extras: map[string]string{
			"PROXY_MOBILE_1_URL": "socks5://user:pass@1.2.3.4:1080",
		},
	}
	red := cfg.Redacted()
	if red["LLM_API_KEY"] != "****3456" {
		t.Errorf("LLM_API_KEY=%q, want ****3456", red["LLM_API_KEY"])
	}
	if red["TELEGRAM_BOT_TOKEN"] != "****" {
		t.Errorf("TELEGRAM_BOT_TOKEN=%q, want ****", red["TELEGRAM_BOT_TOKEN"])
	}
	if red["PROXY_MOBILE_1_URL"] != "****" {
		t.Errorf("PROXY_MOBILE_1_URL=%q, want ****", red["PROXY_MOBILE_1_URL"])
	}
	if strings.Contains(red["LLM_API_KEY"], "secret") || strings.Contains(red["PROXY_MOBILE_1_URL"], "pass") {
		t.Errorf("secret leaked in redacted map")
	}
}

func TestTTSProvider(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte("HARDWARE_DEVICE=cpu"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"", "local", "edge", "auto", "bad"} {
		t.Setenv("TTS_PROVIDER", mode)
		cfg, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		want := mode
		if want == "" {
			want = "auto"
		}
		if cfg.TTSProvider != want {
			t.Fatalf("got %q want %q", cfg.TTSProvider, want)
		}
		invalid := false
		for _, err := range cfg.Validate() {
			if strings.Contains(err.Error(), "TTS_PROVIDER") {
				invalid = true
			}
		}
		if invalid != (mode == "bad") {
			t.Errorf("validation: %s", mode)
		}
	}
}
