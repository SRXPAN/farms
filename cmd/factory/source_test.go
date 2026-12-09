package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"farms/internal/db"
)

func TestCLISourceAddListAndRefanout(t *testing.T) {
	root := t.TempDir()
	var out, errBuf bytes.Buffer
	log := testLogger()

	if code := run([]string{"source", "add", "--root", root, "https://www.youtube.com/watch?v=dQw4w9WgXcQ"}, &out, &errBuf, log); code != 0 {
		t.Fatalf("source add failed (%d): %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "Додано джерело") {
		t.Errorf("unexpected add output: %s", out.String())
	}

	// Re-submitting via youtu.be recognizes existing donor for Re-fanout.
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"source", "add", "--root", root, "https://youtu.be/dQw4w9WgXcQ"}, &out, &errBuf, log); code != 0 {
		t.Fatalf("source add duplicate failed (%d): %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "Re-fanout") {
		t.Errorf("expected Re-fanout notice, got: %s", out.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"source", "list", "--root", root, "--json"}, &out, &errBuf, log); code != 0 {
		t.Fatalf("source list failed (%d): %s", code, errBuf.String())
	}
	var list []db.Source
	if err := json.Unmarshal(out.Bytes(), &list); err != nil || len(list) != 1 || list[0].ExternalID != "dQw4w9WgXcQ" {
		t.Fatalf("unexpected source list JSON: %s (err=%v)", out.String(), err)
	}
}
