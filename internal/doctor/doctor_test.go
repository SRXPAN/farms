package doctor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeValidEnv(t *testing.T, extra map[string]string) string {
	t.Setenv("TELEGRAM_BOT_TOKEN", "")
	t.Setenv("TELEGRAM_CHAT_ID", "")
	t.Helper()
	vals := map[string]string{
		"HARDWARE_DEVICE":    "cuda",
		"LLM_PROVIDER":       "ollama",
		"LLM_BASE_URL":       "http://localhost:11434/v1",
		"LLM_API_KEY":        "",
		"LLM_MODEL":          "qwen2.5:14b",
		"TELEGRAM_BOT_TOKEN": "",
		"TELEGRAM_CHAT_ID":   "",
		"DISK_MIN_FREE_GB":   "15",
		"JITTER_MIN_MINUTES": "-15",
		"JITTER_MAX_MINUTES": "25",
		"HTTP_ADDR":          "127.0.0.1:8080",
	}
	for k, v := range extra {
		vals[k] = v
	}
	var b strings.Builder
	for k, v := range vals {
		b.WriteString(k + "=" + v + "\n")
	}
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func healthyDeps(now time.Time) Deps {
	return Deps{
		LookPath: func(file string) (string, error) {
			return `C:\tools\` + file + ".exe", nil
		},
		Run: func(_ context.Context, name string, _ ...string) (string, error) {
			switch name {
			case "yt-dlp":
				return now.AddDate(0, 0, -5).Format("2006.01.02"), nil
			case "nvidia-smi":
				return "NVIDIA GeForce RTX 5070, 12227 MiB, 572.16", nil
			default:
				return name + " 1.0.0", nil
			}
		},
		HTTPGet: func(_ context.Context, _ string) (int, error) {
			return 200, nil
		},
		FreeBytes: func(_ string) (uint64, error) {
			return 100 * 1024 * 1024 * 1024, nil
		},
		Now: func() time.Time { return now },
	}
}

func findCheck(t *testing.T, checks []Check, name string) Check {
	t.Helper()
	for _, c := range checks {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("check %q not found in %+v", name, checks)
	return Check{}
}

func TestDoctorAllHealthy(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	root := t.TempDir()
	envPath := writeValidEnv(t, nil)

	checks := Run(context.Background(), healthyDeps(now), root, envPath)
	if HasFailures(checks) {
		t.Fatalf("expected no failures, got %+v", checks)
	}
	if c := findCheck(t, checks, "yt-dlp"); c.Status != StatusOK {
		t.Errorf("yt-dlp status=%s, want OK (%s)", c.Status, c.Detail)
	}
	if c := findCheck(t, checks, "gpu"); c.Status != StatusOK {
		t.Errorf("gpu status=%s, want OK", c.Status)
	}
	if c := findCheck(t, checks, "llm"); c.Status != StatusOK {
		t.Errorf("llm status=%s, want OK", c.Status)
	}
}

func TestDoctorCases(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)

	t.Run("missing ffmpeg fails", func(t *testing.T) {
		deps := healthyDeps(now)
		origLook := deps.LookPath
		deps.LookPath = func(file string) (string, error) {
			if file == "ffmpeg" {
				return "", errors.New("not found")
			}
			return origLook(file)
		}
		checks := Run(context.Background(), deps, t.TempDir(), writeValidEnv(t, nil))
		if !HasFailures(checks) {
			t.Fatal("expected failure when ffmpeg missing")
		}
		if c := findCheck(t, checks, "ffmpeg"); c.Status != StatusFAIL {
			t.Errorf("ffmpeg status=%s, want FAIL", c.Status)
		}
	})

	t.Run("missing node warns only", func(t *testing.T) {
		deps := healthyDeps(now)
		origLook := deps.LookPath
		deps.LookPath = func(file string) (string, error) {
			if file == "node" {
				return "", errors.New("not found")
			}
			return origLook(file)
		}
		checks := Run(context.Background(), deps, t.TempDir(), writeValidEnv(t, nil))
		if HasFailures(checks) {
			t.Fatalf("missing optional node should not fail: %+v", checks)
		}
		if c := findCheck(t, checks, "node"); c.Status != StatusWARN {
			t.Errorf("node status=%s, want WARN", c.Status)
		}
	})

	t.Run("old yt-dlp warns", func(t *testing.T) {
		deps := healthyDeps(now)
		origRun := deps.Run
		deps.Run = func(ctx context.Context, name string, args ...string) (string, error) {
			if name == "yt-dlp" {
				return now.AddDate(0, 0, -90).Format("2006.01.02"), nil
			}
			return origRun(ctx, name, args...)
		}
		checks := Run(context.Background(), deps, t.TempDir(), writeValidEnv(t, nil))
		if HasFailures(checks) {
			t.Fatalf("old yt-dlp should only warn: %+v", checks)
		}
		if c := findCheck(t, checks, "yt-dlp"); c.Status != StatusWARN {
			t.Errorf("yt-dlp status=%s, want WARN", c.Status)
		}
	})

	t.Run("missing env fails and skips dependent checks", func(t *testing.T) {
		checks := Run(context.Background(), healthyDeps(now), t.TempDir(), filepath.Join(t.TempDir(), ".env"))
		if c := findCheck(t, checks, ".env"); c.Status != StatusFAIL {
			t.Errorf(".env status=%s, want FAIL", c.Status)
		}
		for _, dep := range []string{"config", "gpu", "llm", "disk"} {
			if c := findCheck(t, checks, dep); c.Status != StatusSKIP {
				t.Errorf("%s status=%s, want SKIP", dep, c.Status)
			}
		}
	})

	t.Run("cuda without nvidia-smi fails", func(t *testing.T) {
		deps := healthyDeps(now)
		origLook := deps.LookPath
		deps.LookPath = func(file string) (string, error) {
			if file == "nvidia-smi" {
				return "", errors.New("not found")
			}
			return origLook(file)
		}
		checks := Run(context.Background(), deps, t.TempDir(), writeValidEnv(t, nil))
		if c := findCheck(t, checks, "gpu"); c.Status != StatusFAIL {
			t.Errorf("gpu status=%s, want FAIL", c.Status)
		}
	})

	t.Run("low disk fails", func(t *testing.T) {
		deps := healthyDeps(now)
		deps.FreeBytes = func(_ string) (uint64, error) {
			return 5 * 1024 * 1024 * 1024, nil
		}
		checks := Run(context.Background(), deps, t.TempDir(), writeValidEnv(t, nil))
		if c := findCheck(t, checks, "disk"); c.Status != StatusFAIL {
			t.Errorf("disk status=%s, want FAIL", c.Status)
		}
	})

	t.Run("ollama unreachable warns", func(t *testing.T) {
		deps := healthyDeps(now)
		deps.HTTPGet = func(_ context.Context, _ string) (int, error) {
			return 0, errors.New("connection refused")
		}
		checks := Run(context.Background(), deps, t.TempDir(), writeValidEnv(t, nil))
		if HasFailures(checks) {
			t.Fatalf("unreachable ollama should warn, not fail: %+v", checks)
		}
		if c := findCheck(t, checks, "llm"); c.Status != StatusWARN {
			t.Errorf("llm status=%s, want WARN", c.Status)
		}
	})

	t.Run("blackwell with old driver fails", func(t *testing.T) {
		deps := healthyDeps(now)
		origRun := deps.Run
		deps.Run = func(ctx context.Context, name string, args ...string) (string, error) {
			if name == "nvidia-smi" {
				return "NVIDIA GeForce RTX 5070, 12227 MiB, 566.36", nil
			}
			return origRun(ctx, name, args...)
		}
		checks := Run(context.Background(), deps, t.TempDir(), writeValidEnv(t, nil))
		if c := findCheck(t, checks, "gpu"); c.Status != StatusFAIL {
			t.Errorf("gpu status=%s, want FAIL for old Blackwell driver", c.Status)
		}
	})

	t.Run("auto mode detects nvidia and amd/bundled fonts", func(t *testing.T) {
		root := t.TempDir()
		ytDir := filepath.Join(root, "tools", "yt-dlp")
		fontsDir := filepath.Join(root, "data", "assets", "fonts")
		if err := os.MkdirAll(ytDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(fontsDir, 0o755); err != nil {
			t.Fatal(err)
		}
		bundledYt := filepath.Join(ytDir, "yt-dlp.exe")
		if err := os.WriteFile(bundledYt, []byte("stub"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(fontsDir, "Montserrat-Bold.ttf"), []byte("ttf-bytes"), 0o644); err != nil {
			t.Fatal(err)
		}

		deps := healthyDeps(now)
		origLook := deps.LookPath
		deps.LookPath = func(file string) (string, error) {
			if file == "yt-dlp" {
				return bundledYt, nil
			}
			return origLook(file)
		}
		checks := Run(context.Background(), deps, root, writeValidEnv(t, map[string]string{"HARDWARE_DEVICE": "auto"}))
		if HasFailures(checks) {
			t.Fatalf("auto mode nvidia failed: %+v", checks)
		}
		if c := findCheck(t, checks, "yt-dlp"); c.Status != StatusOK || !strings.Contains(c.Detail, "[bundled]") {
			t.Errorf("expected bundled yt-dlp detail, got %+v", c)
		}
		if c := findCheck(t, checks, "fonts"); c.Status != StatusOK || !strings.Contains(c.Detail, "Montserrat-Bold.ttf") {
			t.Errorf("expected fonts OK with Montserrat-Bold.ttf, got %+v", c)
		}
		if c := findCheck(t, checks, "gpu"); c.Status != StatusOK || !strings.Contains(c.Detail, "ML=cuda") {
			t.Errorf("expected auto gpu OK with ML=cuda, got %+v", c)
		}

		// Without nvidia-smi, Windows host with AMD Radeon reports ML=cpu and h264_amf.
		depsAMD := deps
		depsAMD.LookPath = func(file string) (string, error) {
			if file == "nvidia-smi" {
				return "", errors.New("not found")
			}
			return deps.LookPath(file)
		}
		origRun := deps.Run
		depsAMD.Run = func(ctx context.Context, name string, args ...string) (string, error) {
			if name == "powershell" {
				return "GPU=AMD Radeon RX 6600 XT|DRV=32.0.21030.2001", nil
			}
			return origRun(ctx, name, args...)
		}
		checksAMD := Run(context.Background(), depsAMD, root, writeValidEnv(t, map[string]string{"HARDWARE_DEVICE": "auto"}))
		if c := findCheck(t, checksAMD, "gpu"); c.Status != StatusOK || !strings.Contains(c.Detail, "ML=cpu") {
			t.Errorf("expected auto AMD fallback with ML=cpu, got %+v", c)
		}
		if c := findCheck(t, checksAMD, "ctranslate2"); c.Status != StatusOK || !strings.Contains(c.Detail, "cpu/int8") {
			t.Errorf("expected ctranslate2 cpu/int8 OK, got %+v", c)
		}
	})
}

func TestWriteJSONAndTable(t *testing.T) {
	checks := []Check{
		{Name: "ffmpeg", Status: StatusOK, Detail: "ok", Required: true},
		{Name: "node", Status: StatusWARN, Detail: "missing", Required: false},
	}

	var jsonBuf bytes.Buffer
	if err := WriteJSON(&jsonBuf, checks); err != nil {
		t.Fatalf("WriteJSON error: %v", err)
	}
	var parsed struct {
		HasFailures bool           `json:"has_failures"`
		Summary     map[string]int `json:"summary"`
		Checks      []Check        `json:"checks"`
	}
	if err := json.Unmarshal(jsonBuf.Bytes(), &parsed); err != nil {
		t.Fatalf("invalid JSON output: %v", err)
	}
	if parsed.HasFailures || parsed.Summary["ok"] != 1 || parsed.Summary["warn"] != 1 || len(parsed.Checks) != 2 {
		t.Fatalf("unexpected parsed JSON: %+v", parsed)
	}

	var tblBuf bytes.Buffer
	if err := WriteTable(&tblBuf, checks); err != nil {
		t.Fatalf("WriteTable error: %v", err)
	}
	if !strings.Contains(tblBuf.String(), "OK=1, WARN=1, FAIL=0, SKIP=0") {
		t.Errorf("unexpected table summary: %s", tblBuf.String())
	}
}
