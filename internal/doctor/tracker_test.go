package doctor

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestDoctorTrackerCheck(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

	t.Run("unconfigured tracker returns SKIP", func(t *testing.T) {
		checks := Run(context.Background(), healthyDeps(now), t.TempDir(), writeValidEnv(t, nil))
		if HasFailures(checks) {
			t.Fatalf("expected no failures: %+v", checks)
		}
		if c := findCheck(t, checks, "tracker"); c.Status != StatusSKIP {
			t.Errorf("tracker status=%s, want SKIP (%s)", c.Status, c.Detail)
		}
	})

	t.Run("configured valid tracker returns OK", func(t *testing.T) {
		env := writeValidEnv(t, map[string]string{
			"TRACKER_ORIGIN":         "https://go.example.com",
			"TRACKER_SIGNING_SECRET": strings.Repeat("s", 32),
			"TRACKER_PULL_TOKEN":     strings.Repeat("p", 32),
		})
		checks := Run(context.Background(), healthyDeps(now), t.TempDir(), env)
		if c := findCheck(t, checks, "tracker"); c.Status != StatusOK || !strings.Contains(c.Detail, "https://go.example.com") {
			t.Errorf("tracker check=%+v, want OK", c)
		}
	})

	t.Run("invalid tracker returns WARN without failing doctor", func(t *testing.T) {
		env := writeValidEnv(t, map[string]string{
			"TRACKER_ORIGIN": "http://insecure.example.com",
		})
		checks := Run(context.Background(), healthyDeps(now), t.TempDir(), env)
		if HasFailures(checks) {
			t.Fatalf("bad optional tracker should warn, not fail: %+v", checks)
		}
		if c := findCheck(t, checks, "tracker"); c.Status != StatusWARN {
			t.Errorf("tracker status=%s, want WARN", c.Status)
		}
	})
}
