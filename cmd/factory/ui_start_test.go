package main

import (
	"bytes"
	"encoding/json"
	"farms/internal/server"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestUILockBeforeMigration(t *testing.T) {
	root := t.TempDir()
	lock, err := server.LockScheduler(root)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	var out bytes.Buffer
	code := run([]string{"ui", "--addr", "127.0.0.1:0", "--root", root, "--no-browser"}, &out, &out, testLogger())
	if code != 1 || !strings.Contains(out.String(), "scheduler.lock") || strings.Contains(out.String(), "Visual Workbench") {
		t.Fatal(code, out.String())
	}
	if _, err := os.Stat(filepath.Join(root, "data", "factory.db")); !os.IsNotExist(err) {
		t.Fatal("second UI opened DB", err)
	}
}

func TestUIRoot(t *testing.T) {
	root := t.TempDir()
	exe := filepath.Join(root, "bin", "factory.exe")
	if err := os.MkdirAll(filepath.Dir(exe), 0700); err != nil {
		t.Fatal(err)
	}
	makeProject := func(dir string) {
		t.Helper()
		if err := os.Mkdir(filepath.Join(dir, "config"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, ".env"), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	makeProject(root)
	if got := uiRoot(filepath.Dir(exe), exe); got != root {
		t.Fatal(got)
	}
	cwd := t.TempDir()
	if got := uiRoot(cwd, exe); got != root {
		t.Fatal(got)
	}
	makeProject(cwd)
	if got := uiRoot(cwd, exe); got != cwd {
		t.Fatal(got)
	}
}

func TestUIReopen(t *testing.T) {
	root := t.TempDir()
	id := uiInstance(root, filepath.Join(root, ".env"), "", false)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/info" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"version": Version, "workbench_instance": id, "git_commit": server.Build().Commit})
	}))
	defer ts.Close()
	var out bytes.Buffer
	args := []string{"ui", "--addr", ts.Listener.Addr().String(), "--root", root, "--no-browser"}
	if code := run(args, &out, &out, testLogger()); code != 0 || !strings.Contains(out.String(), ts.URL+"/") || !strings.Contains(out.String(), "уже запущено") {
		t.Fatal(code, out.String())
	}
	if _, err := os.Stat(filepath.Join(root, "data")); !os.IsNotExist(err) {
		t.Fatal("reopening must not create data directory", err)
	}
	if code := run(append(args, "--db", filepath.Join(root, "other.db")), &out, &out, testLogger()); code != 1 {
		t.Fatal("other database reused", code)
	}
}

func TestUIBusyPort(t *testing.T) {
	var followed atomic.Bool
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/info" {
			followed.Store(true)
			return
		}
		http.Redirect(w, r, "/other", http.StatusFound)
	}))
	defer ts.Close()
	addr := ts.Listener.Addr().String()
	if ln, _, err := bindUI(addr, "id", false); err == nil || ln != nil {
		t.Fatal("explicit address silently changed")
	}
	ln, existing, err := bindUI(addr, "id", true)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if existing != "" || ln.Addr().String() == addr || !ln.Addr().(*net.TCPAddr).IP.IsLoopback() || followed.Load() {
		t.Fatal(ln.Addr(), existing, followed.Load())
	}
	for _, bad := range []string{"0.0.0.0:8080", "example.org:8080", "127.0.0.1:65536", "127.0.0.1:abc"} {
		if ln, _, err := bindUI(bad, "id", true); err == nil {
			ln.Close()
			t.Fatal(bad)
		}
	}
}
