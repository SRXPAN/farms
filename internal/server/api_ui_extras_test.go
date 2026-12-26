package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestUIExtrasFactsChangelogAndSafeLogsClean(t *testing.T) {
	srv, _, root := newTestServer(t)

	// Empty facts lookup returns null cleanly.
	reqFacts := httptest.NewRequest(http.MethodGet, "/api/studio/script/facts?topic_id=top_missing", nil)
	reqFacts.Host = "127.0.0.1:8080"
	recFacts := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recFacts, reqFacts)
	if recFacts.Code != http.StatusOK {
		t.Fatalf("facts status=%d body=%s", recFacts.Code, recFacts.Body.String())
	}
	if recFacts.Body.String() != "{\"fact\":null}\n" {
		t.Fatalf("expected null fact, got %s", recFacts.Body.String())
	}

	// Changelog returns valid JSON list even outside a git repo.
	reqLog := httptest.NewRequest(http.MethodGet, "/api/system/changelog", nil)
	reqLog.Host = "127.0.0.1:8080"
	recLog := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recLog, reqLog)
	if recLog.Code != http.StatusOK {
		t.Fatalf("changelog status=%d body=%s", recLog.Code, recLog.Body.String())
	}
	var cl struct {
		Commits []changelogCommit `json:"commits"`
	}
	if err := json.Unmarshal(recLog.Body.Bytes(), &cl); err != nil {
		t.Fatal(err)
	}

	// Prepare old audit files, empty/old logs, and protected files.
	auditDir := filepath.Join(root, "temp", "ui_audit")
	if err := os.MkdirAll(auditDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(auditDir, "shot.png"), make([]byte, 128), 0o600); err != nil {
		t.Fatal(err)
	}
	keepTemp := filepath.Join(root, "temp", "active.txt")
	if err := os.WriteFile(keepTemp, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	logsDir := filepath.Join(root, "logs")
	if err := os.MkdirAll(logsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	keepLog := filepath.Join(logsDir, "desktop_backend.log")
	if err := os.WriteFile(keepLog, []byte("active log"), 0o600); err != nil {
		t.Fatal(err)
	}
	oldLog := filepath.Join(logsDir, "old.log.old")
	if err := os.WriteFile(oldLog, []byte("stale"), 0o600); err != nil {
		t.Fatal(err)
	}
	emptyLog := filepath.Join(logsDir, "empty.log")
	if err := os.WriteFile(emptyLog, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	reqClean := httptest.NewRequest(http.MethodPost, "/api/maintenance/logs/clean", nil)
	reqClean.Host = "127.0.0.1:8080"
	reqClean.Header.Set("X-Factory-UI", "1")
	recClean := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recClean, reqClean)
	if recClean.Code != http.StatusOK {
		t.Fatalf("clean status=%d body=%s", recClean.Code, recClean.Body.String())
	}
	var cleaned struct {
		RemovedFiles int   `json:"removed_files"`
		FreedBytes   int64 `json:"freed_bytes"`
	}
	if err := json.Unmarshal(recClean.Body.Bytes(), &cleaned); err != nil {
		t.Fatal(err)
	}
	if cleaned.RemovedFiles != 3 || cleaned.FreedBytes != 133 {
		t.Fatalf("unexpected clean result: %+v", cleaned)
	}
	if _, err := os.Stat(keepTemp); err != nil {
		t.Fatalf("expected active temp file preserved: %v", err)
	}
	if _, err := os.Stat(keepLog); err != nil {
		t.Fatalf("expected desktop_backend.log preserved: %v", err)
	}
}
