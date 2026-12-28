package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSpending(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	for text, want := range map[string]struct {
		s  Spending
		ok bool
	}{
		"":                              {Spending{Daily: 500000, Video: 96000}, true},
		"LLM_DAILY_TOKEN_LIMIT=0\n":     {Spending{Video: 96000}, true},
		"LLM_DAILY_TOKEN_LIMIT=12,5\n":  {ok: false},
		"LLM_VIDEO_TOKEN_LIMIT=-1\n":    {ok: false},
		"LLM_MONTHLY_CAP_USD=10\n":      {ok: false},
		"LLM_INPUT_USD_PER_MILLION=0,3": {ok: false},
		"LLM_PRICED_MODEL=m\nLLM_INPUT_USD_PER_MILLION=0.3\nLLM_OUTPUT_USD_PER_MILLION=2.5\nLLM_MONTHLY_CAP_USD=10\n": {Spending{0.3, 2.5, 10, true, 500000, 96000}, true},
		"LLM_PRICED_MODEL=old\nLLM_INPUT_USD_PER_MILLION=0.3\nLLM_OUTPUT_USD_PER_MILLION=2.5\n":                       {Spending{0.3, 2.5, 0, false, 500000, 96000}, true},
	} {
		if err := os.WriteFile(path, []byte("LLM_MODEL=m\n"+text), 0o600); err != nil {
			t.Fatal(err)
		}
		cfg, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := cfg.Spending(); (err == nil) != want.ok || want.ok && got != want.s {
			t.Errorf("%q: %+v %v", text, got, err)
		}
	}
}
