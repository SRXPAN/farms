package doctor

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestDoctorAndroidToolsSkipAndOK(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

	t.Run("missing adb and scrcpy yield SKIP without failure", func(t *testing.T) {
		deps := healthyDeps(now)
		origLook := deps.LookPath
		deps.LookPath = func(file string) (string, error) {
			if file == "adb" || file == "scrcpy" {
				return "", errors.New("not found")
			}
			return origLook(file)
		}
		checks := Run(context.Background(), deps, t.TempDir(), writeValidEnv(t, nil))
		if HasFailures(checks) {
			t.Fatalf("missing adb/scrcpy must not fail doctor: %+v", checks)
		}
		for _, name := range []string{"adb", "scrcpy"} {
			c := findCheck(t, checks, name)
			if c.Status != StatusSKIP || c.Required {
				t.Errorf("%s check=%+v, want non-required SKIP", name, c)
			}
		}
	})

	t.Run("installed adb and scrcpy yield OK", func(t *testing.T) {
		deps := healthyDeps(now)
		origRun := deps.Run
		deps.Run = func(ctx context.Context, name string, args ...string) (string, error) {
			switch name {
			case "adb":
				return "Android Debug Bridge version 1.0.41", nil
			case "scrcpy":
				return "scrcpy 3.1 <https://github.com/Genymobile/scrcpy>", nil
			default:
				return origRun(ctx, name, args...)
			}
		}
		checks := Run(context.Background(), deps, t.TempDir(), writeValidEnv(t, nil))
		if HasFailures(checks) {
			t.Fatalf("expected no failures: %+v", checks)
		}
		if c := findCheck(t, checks, "adb"); c.Status != StatusOK || !strings.Contains(c.Detail, "1.0.41") {
			t.Errorf("adb check=%+v", c)
		}
		if c := findCheck(t, checks, "scrcpy"); c.Status != StatusOK || !strings.Contains(c.Detail, "3.1") {
			t.Errorf("scrcpy check=%+v", c)
		}
	})

	t.Run("invalid configured ADB_PATH warns without failure", func(t *testing.T) {
		deps := healthyDeps(now)
		origLook := deps.LookPath
		deps.LookPath = func(file string) (string, error) {
			if strings.Contains(file, "missing-adb") {
				return "", errors.New("not found")
			}
			return origLook(file)
		}
		envPath := writeValidEnv(t, map[string]string{
			"ADB_PATH": `C:\missing-adb\adb.exe`,
		})
		checks := Run(context.Background(), deps, t.TempDir(), envPath)
		if HasFailures(checks) {
			t.Fatalf("bad ADB_PATH should warn, not fail: %+v", checks)
		}
		if c := findCheck(t, checks, "adb"); c.Status != StatusWARN {
			t.Errorf("adb status=%s, want WARN", c.Status)
		}
	})
}
