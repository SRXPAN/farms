package doctor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"farms/internal/config"
	"farms/internal/vault"
)

func TestKeysAndNamesInWords(t *testing.T) {
	if !vault.Supported {
		t.Skip("лише Windows")
	}
	env := filepath.Join(t.TempDir(), ".env")
	load := func(text string) config.Config {
		t.Helper()
		if text != "" {
			if err := os.WriteFile(env, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		cfg, err := config.Load(env)
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	cfg := load("PEXELS_API_KEI=doctor-marker-01\nPIXABAY_API_KEY=doctor-marker-02\nPROXY_US=http://a:b@c.example:1\n")
	if c := checkNames(cfg, env); c.Status != StatusWARN || !strings.Contains(c.Detail, "PEXELS_API_KEI (можливо, PEXELS_API_KEY)") || strings.Contains(c.Detail, "marker") {
		t.Fatal(c)
	}
	if c := checkKeys(cfg, env); c.Status != StatusWARN || !strings.Contains(c.Detail, "ключі: 2") {
		t.Fatal(c)
	}
	if _, err := config.Protect(env); err != nil {
		t.Fatal(err)
	}
	if c := checkKeys(load(""), env); c.Status != StatusOK || !strings.Contains(c.Detail, "зашифровано") {
		t.Fatal(c)
	}
	if err := os.WriteFile(vault.Path(env), []byte("broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if c := checkKeys(load(""), env); c.Status != StatusFAIL {
		t.Fatal(c)
	}
}
