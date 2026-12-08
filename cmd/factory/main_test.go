package main

import (
	"bytes"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestRunVersionHelpAndUnknown(t *testing.T) {
	var out, errBuf bytes.Buffer

	if code := run([]string{"version"}, &out, &errBuf, testLogger()); code != 0 {
		t.Fatalf("version exit=%d, want 0", code)
	}
	if got := strings.TrimSpace(out.String()); got != Version {
		t.Errorf("version output=%q, want %q", got, Version)
	}

	out.Reset()
	if code := run([]string{"help"}, &out, &errBuf, testLogger()); code != 0 {
		t.Fatalf("help exit=%d, want 0", code)
	}
	if !strings.Contains(out.String(), "doctor") || !strings.Contains(out.String(), "map") {
		t.Errorf("help missing commands: %s", out.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"bogus"}, &out, &errBuf, testLogger()); code != 2 {
		t.Fatalf("unknown command exit=%d, want 2", code)
	}
}

func TestResolveDoctorEnvPath(t *testing.T) {
	gotDefault := resolveDoctorEnvPath(`C:\Farms`, ".env", false)
	wantDefault := filepath.Join(`C:\Farms`, ".env")
	if gotDefault != wantDefault {
		t.Errorf("default env with --root: got %q, want %q", gotDefault, wantDefault)
	}

	gotExplicit := resolveDoctorEnvPath(`C:\Farms`, `.\custom.env`, true)
	if gotExplicit != `.\custom.env` {
		t.Errorf("explicit --env with --root: got %q, want .\\custom.env", gotExplicit)
	}

	gotHere := resolveDoctorEnvPath(".", ".env", false)
	if gotHere != ".env" {
		t.Errorf("default root: got %q, want .env", gotHere)
	}
}

func TestRunMapAndCheck(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module farms\n\ngo 1.23\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "internal", "demo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "internal", "demo", "demo.go"), []byte("// Package demo works.\npackage demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mapFile := filepath.Join(root, "PROJECT_MAP.md")
	if err := os.WriteFile(mapFile, []byte("# Title\n\n<!-- AUTO:BEGIN -->\nold\n<!-- AUTO:END -->\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var out, errBuf bytes.Buffer
	if code := run([]string{"map", "--root", root, "--check"}, &out, &errBuf, testLogger()); code != 1 {
		t.Fatalf("expected --check exit 1 when stale, got %d", code)
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"map", "--root", root}, &out, &errBuf, testLogger()); code != 0 {
		t.Fatalf("expected map update exit 0, got %d (%s)", code, errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"map", "--root", root, "--check"}, &out, &errBuf, testLogger()); code != 0 {
		t.Fatalf("expected --check exit 0 after update, got %d (%s)", code, errBuf.String())
	}
}
