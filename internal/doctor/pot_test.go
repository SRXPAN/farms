package doctor

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestCheckPotProvider(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)

	t.Run("empty skips", func(t *testing.T) {
		t.Setenv("YTDLP_POT_PROVIDER_URL", "")
		envPath := writeValidEnv(t, nil)
		checks := Run(context.Background(), healthyDeps(now), t.TempDir(), envPath)
		c := findCheck(t, checks, "bgutil:pot")
		if c.Status != StatusSKIP || c.Required {
			t.Fatalf("got %+v, want optional SKIP", c)
		}
		if !strings.Contains(c.Detail, "YTDLP_POT_PROVIDER_URL не задано") {
			t.Fatalf("unexpected detail: %q", c.Detail)
		}
	})

	t.Run("invalid url warns", func(t *testing.T) {
		t.Setenv("YTDLP_POT_PROVIDER_URL", "not-a-valid-url")
		envPath := writeValidEnv(t, nil)
		checks := Run(context.Background(), healthyDeps(now), t.TempDir(), envPath)
		// Invalid YTDLP_POT_PROVIDER_URL causes config.Validate() to fail, and checkPotProvider to WARN.
		c := findCheck(t, checks, "bgutil:pot")
		if c.Status != StatusWARN || c.Required {
			t.Fatalf("got %+v, want optional WARN", c)
		}
	})

	t.Run("reachable 200 ok", func(t *testing.T) {
		t.Setenv("YTDLP_POT_PROVIDER_URL", "http://127.0.0.1:4416")
		envPath := writeValidEnv(t, map[string]string{"YTDLP_POT_PROVIDER_URL": "http://127.0.0.1:4416"})
		deps := healthyDeps(now)
		var probed string
		deps.HTTPGet = func(_ context.Context, url string) (int, error) {
			if strings.Contains(url, ":4416") {
				probed = url
				return 404, nil // < 500 proves bgutil HTTP listener is reachable
			}
			return 200, nil
		}
		checks := Run(context.Background(), deps, t.TempDir(), envPath)
		if HasFailures(checks) {
			t.Fatalf("unexpected failure: %+v", checks)
		}
		c := findCheck(t, checks, "bgutil:pot")
		if c.Status != StatusOK || c.Required || probed != "http://127.0.0.1:4416" {
			t.Fatalf("got %+v probed=%q, want OK", c, probed)
		}
	})

	t.Run("unreachable warns with fallback hint", func(t *testing.T) {
		t.Setenv("YTDLP_POT_PROVIDER_URL", "http://127.0.0.1:4416")
		envPath := writeValidEnv(t, map[string]string{"YTDLP_POT_PROVIDER_URL": "http://127.0.0.1:4416"})
		deps := healthyDeps(now)
		deps.HTTPGet = func(_ context.Context, url string) (int, error) {
			if strings.Contains(url, ":4416") {
				return 0, errors.New("connection refused")
			}
			return 200, nil
		}
		checks := Run(context.Background(), deps, t.TempDir(), envPath)
		if HasFailures(checks) {
			t.Fatalf("unreachable bgutil should warn, not fail: %+v", checks)
		}
		c := findCheck(t, checks, "bgutil:pot")
		if c.Status != StatusWARN || !strings.Contains(c.Detail, "fallback") {
			t.Fatalf("got %+v, want WARN with fallback message", c)
		}
	})
}
