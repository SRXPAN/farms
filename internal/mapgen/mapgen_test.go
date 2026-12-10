package mapgen

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTestFile(t *testing.T, root, rel, content string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestGenerateAndSyncPreservesManualNotes(t *testing.T) {
	root := t.TempDir()

	writeTestFile(t, root, "go.mod", "module farms\n\ngo 1.23\n")
	writeTestFile(t, root, "CLAUDE.md", "# CLAUDE\n")
	writeTestFile(t, root, ".env", "LLM_API_KEY=super-secret-value\n")
	writeTestFile(t, root, "internal/demo/demo.go", "// Package demo handles demo orchestration. Extra sentence.\npackage demo\n")
	writeTestFile(t, root, "internal/demo/demo_test.go", "package demo\n")
	writeTestFile(t, root, "contracts/sample.schema.json", `{
  "$id": "farms/contracts/sample",
  "title": "Sample",
  "required": ["id"],
  "properties": {"id": {"type": "string"}, "name": {"type": "string"}}
}`)
	writeTestFile(t, root, "migrations/0001_init.sql", "-- Initial core schema\nCREATE TABLE t(id TEXT);\n")
	writeTestFile(t, root, "config/recipes/long_talking_basic.json", `{"recipe_id":"long_talking_basic","source_type":"long_talking"}`)
	writeTestFile(t, root, "adapters/ingestion/yt_dlp/adapter.json", `{
  "name": "yt-dlp",
  "stage": "ingestion",
  "runtime": "binary",
  "gpu_required": false,
  "timeout_sec": 300,
  "idle_timeout_sec": 60,
  "supports_batch": false
}`)
	// Ignored adapter venv should not be scanned.
	writeTestFile(t, root, "adapters/ingestion/yt_dlp/.venv/adapter.json", `{"name":"ignored"}`)

	mapPath := filepath.Join(root, "PROJECT_MAP.md")
	initialMap := "# Header Manual\n\nNote: mentions `<!-- AUTO:BEGIN -->` and `<!-- AUTO:END -->` in prose.\n\n<!-- AUTO:BEGIN -->\nstale\n<!-- AUTO:END -->\n\n## Footer Manual\nKeep me.\n"
	if err := os.WriteFile(mapPath, []byte(initialMap), 0o644); err != nil {
		t.Fatal(err)
	}

	gen, err := Generate(root)
	if err != nil {
		t.Fatalf("Generate failed: %v", err)
	}

	for _, want := range []string{
		"farms/internal/demo",
		"Package demo handles demo orchestration.",
		"farms/contracts/sample",
		"migrations/0001_init.sql",
		"Initial core schema",
		"long_talking_basic",
		"`yt-dlp`",
		"300 / 60",
	} {
		if !strings.Contains(gen, want) {
			t.Errorf("generated map missing %q:\n%s", want, gen)
		}
	}
	for _, forbid := range []string{"super-secret-value", ".env\n", "ignored"} {
		if strings.Contains(gen, forbid) {
			t.Errorf("generated map leaked forbidden %q", forbid)
		}
	}

	changed, err := Sync(mapPath, gen, false)
	if err != nil || !changed {
		t.Fatalf("first Sync: changed=%v err=%v", changed, err)
	}

	updatedRaw, err := os.ReadFile(mapPath)
	if err != nil {
		t.Fatal(err)
	}
	updatedText := string(updatedRaw)
	if !strings.Contains(updatedText, "# Header Manual") || !strings.Contains(updatedText, "Keep me.") {
		t.Errorf("manual sections were not preserved:\n%s", updatedText)
	}

	// Second check should report up to date.
	changed, err = Sync(mapPath, gen, true)
	if err != nil || changed {
		t.Fatalf("expected checkOnly=true to report unchanged, got changed=%v err=%v", changed, err)
	}

	// Mutating a package should cause checkOnly=true to report changed=true.
	writeTestFile(t, root, "internal/extra/extra.go", "// Package extra adds features.\npackage extra\n")
	gen2, err := Generate(root)
	if err != nil {
		t.Fatal(err)
	}
	changed, err = Sync(mapPath, gen2, true)
	if err != nil || !changed {
		t.Fatalf("expected checkOnly=true to detect drift, got changed=%v err=%v", changed, err)
	}
}

// Regression (audit B1): runtime dirs such as /outbox are ignored only at the repository root,
// so a Go package named internal/outbox must still appear in the generated map.
func TestGenerateMapsNestedPackagesNamedLikeRuntimeDirs(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "go.mod", "module farms\n\ngo 1.23\n")
	writeTestFile(t, root, "internal/outbox/outbox.go", "// Package outbox exports packages.\npackage outbox\n")
	writeTestFile(t, root, "internal/temp/temp.go", "// Package temp is a nested temp package.\npackage temp\n")
	writeTestFile(t, root, "internal/outbox/__pycache__/junk.go", "package junk\n")
	writeTestFile(t, root, "outbox/2026-01-01/acc/pub/leak.go", "// Package leak must never be mapped.\npackage leak\n")

	gen, err := Generate(root)
	if err != nil {
		t.Fatalf("Generate failed: %v", err)
	}
	for _, want := range []string{"farms/internal/outbox", "Package outbox exports packages.", "farms/internal/temp"} {
		if !strings.Contains(gen, want) {
			t.Errorf("generated map missing %q:\n%s", want, gen)
		}
	}
	for _, forbid := range []string{"leak", "junk"} {
		if strings.Contains(gen, forbid) {
			t.Errorf("generated map must not contain %q:\n%s", forbid, gen)
		}
	}
}

func TestSkipDirOnlyAnchorsRuntimeDirsAtRoot(t *testing.T) {
	root := filepath.Join("C:", "repo")
	cases := []struct {
		path string
		want bool
	}{
		{filepath.Join(root, "outbox"), true},
		{filepath.Join(root, "internal", "outbox"), false},
		{filepath.Join(root, "adapters", "x", ".venv"), true},
		{filepath.Join(root, "internal", "db", "__pycache__"), true},
		{filepath.Join(root, "internal", "tools"), false},
	}
	for _, tc := range cases {
		if got := skipDir(root, tc.path, filepath.Base(tc.path)); got != tc.want {
			t.Errorf("skipDir(%q)=%v, want %v", tc.path, got, tc.want)
		}
	}
}
