package server

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func saveFilesByExt(v firstRunView) map[string]firstRunSavedFile {
	out := make(map[string]firstRunSavedFile, len(v.SavedFiles))
	for _, f := range v.SavedFiles {
		out[f.Ext] = f
	}
	return out
}

func TestUXFileCollisionPreservesAllSidecars(t *testing.T) {
	s, call := newcomer(t)
	id := s.ordered(t, call)
	s.finished(t, id)

	dir := videosFolder()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		".srt": "user-keep-srt",
		".txt": "user-keep-txt",
		".jpg": "user-keep-jpg",
	}
	for ext, body := range want {
		if err := os.WriteFile(filepath.Join(dir, "Calm morning"+ext), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	res := call("POST", "/save", map[string]any{}, 200)
	if filepath.Base(res.Saved) != "Calm morning (2).mp4" {
		t.Fatalf("expected common free stem Calm morning (2).mp4, got %s", res.Saved)
	}
	for ext, body := range want {
		got, err := os.ReadFile(filepath.Join(dir, "Calm morning"+ext))
		if err != nil || string(got) != body {
			t.Errorf("existing Calm morning%s was modified: err=%v got=%q", ext, err, string(got))
		}
	}
	newStem := strings.TrimSuffix(res.Saved, ".mp4")
	for _, ext := range []string{".mp4", ".srt", ".jpg", ".txt"} {
		if _, err := os.Stat(newStem + ext); err != nil {
			t.Errorf("expected exported %s%s to exist: %v", filepath.Base(newStem), ext, err)
		}
	}
	byExt := saveFilesByExt(res)
	for _, ext := range []string{".mp4", ".srt", ".jpg", ".txt"} {
		if byExt[ext].Status != "written" {
			t.Errorf("ext %s status = %q, want written", ext, byExt[ext].Status)
		}
	}
}

func TestUXFileSingleExtensionAndDifferentMP4Collisions(t *testing.T) {
	t.Run("single_txt_collision", func(t *testing.T) {
		s, call := newcomer(t)
		id := s.ordered(t, call)
		s.finished(t, id)
		dir := videosFolder()
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		txtPath := filepath.Join(dir, "Calm morning.txt")
		if err := os.WriteFile(txtPath, []byte("my notes"), 0o600); err != nil {
			t.Fatal(err)
		}
		res := call("POST", "/save", map[string]any{}, 200)
		if filepath.Base(res.Saved) != "Calm morning (2).mp4" {
			t.Fatalf("got %s, want Calm morning (2).mp4", res.Saved)
		}
		got, err := os.ReadFile(txtPath)
		if err != nil || string(got) != "my notes" {
			t.Fatalf("user txt overwritten: err=%v got=%q", err, string(got))
		}
	})

	t.Run("different_mp4_collision", func(t *testing.T) {
		s, call := newcomer(t)
		id := s.ordered(t, call)
		s.finished(t, id)
		dir := videosFolder()
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		mp4Path := filepath.Join(dir, "Calm morning.mp4")
		if err := os.WriteFile(mp4Path, []byte("different video"), 0o600); err != nil {
			t.Fatal(err)
		}
		res := call("POST", "/save", map[string]any{}, 200)
		if filepath.Base(res.Saved) != "Calm morning (2).mp4" {
			t.Fatalf("got %s, want Calm morning (2).mp4", res.Saved)
		}
		got, err := os.ReadFile(mp4Path)
		if err != nil || string(got) != "different video" {
			t.Fatalf("user mp4 overwritten: err=%v got=%q", err, string(got))
		}
	})

	t.Run("exclusive_writer_never_replaces_existing", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "race.txt")
		if err := os.WriteFile(target, []byte("first"), 0o600); err != nil {
			t.Fatal(err)
		}
		err := writeBytesExclusive(target, []byte("second"))
		if !errors.Is(err, os.ErrExist) {
			t.Fatalf("expected os.ErrExist, got %v", err)
		}
		got, _ := os.ReadFile(target)
		if string(got) != "first" {
			t.Fatalf("existing file overwritten: %q", string(got))
		}
	})
}

func TestUXFileRepeatRestoresMissingSidecarAndPreservesUserTxt(t *testing.T) {
	s, call := newcomer(t)
	id := s.ordered(t, call)
	s.finished(t, id)

	first := call("POST", "/save", map[string]any{}, 200)
	stem := strings.TrimSuffix(first.Saved, ".mp4")
	if err := os.Remove(stem + ".srt"); err != nil {
		t.Fatal(err)
	}
	const userTxt = "мій власний опис"
	if err := os.WriteFile(stem+".txt", []byte(userTxt), 0o600); err != nil {
		t.Fatal(err)
	}

	repeat := call("POST", "/save", map[string]any{}, 200)
	if repeat.Saved != first.Saved {
		t.Fatalf("repeat save created a new stem: %s (want %s)", repeat.Saved, first.Saved)
	}
	if _, err := os.Stat(stem + ".srt"); err != nil {
		t.Fatalf("missing SRT was not restored: %v", err)
	}
	gotTxt, err := os.ReadFile(stem + ".txt")
	if err != nil || string(gotTxt) != userTxt {
		t.Fatalf("modified TXT was overwritten: err=%v got=%q", err, string(gotTxt))
	}
	byExt := saveFilesByExt(repeat)
	if byExt[".mp4"].Status != "existing" || byExt[".srt"].Status != "written" ||
		byExt[".jpg"].Status != "existing" || byExt[".txt"].Status != "preserved_user_file" {
		t.Fatalf("unexpected statuses: %+v", byExt)
	}
}

func TestUXFilePartialFailureRetryAndConcurrency(t *testing.T) {
	t.Run("partial_sidecar_failure_and_retry_without_rerender", func(t *testing.T) {
		s, call := newcomer(t)
		id := s.ordered(t, call)
		s.finished(t, id)

		first := call("POST", "/save", map[string]any{}, 200)
		stem := strings.TrimSuffix(first.Saved, ".mp4")
		srtPath := stem + ".srt"
		if err := os.Remove(srtPath); err != nil {
			t.Fatal(err)
		}
		// Make SRT path an unwriteable directory collision to trigger a partial sidecar failure.
		if err := os.Mkdir(srtPath, 0o700); err != nil {
			t.Fatal(err)
		}
		partial := call("POST", "/save", map[string]any{}, 200)
		if partial.Saved != first.Saved {
			t.Fatalf("mp4 path changed on partial sidecar failure: %s", partial.Saved)
		}
		byExt := saveFilesByExt(partial)
		if byExt[".mp4"].Status != "existing" || byExt[".srt"].Status != "preserved_user_file" {
			t.Fatalf("expected existing mp4 and preserved colliding srt entry, got %+v", byExt)
		}
		// Clear the blocking directory and repeat: SRT is restored cleanly without re-render.
		if err := os.Remove(srtPath); err != nil {
			t.Fatal(err)
		}
		fixed := call("POST", "/save", map[string]any{}, 200)
		if saveFilesByExt(fixed)[".srt"].Status != "written" {
			t.Fatalf("expected srt written after clearing blocker, got %+v", fixed.SavedFiles)
		}
		if _, err := os.Stat(srtPath); err != nil {
			t.Fatalf("srt still missing: %v", err)
		}
	})

	t.Run("concurrent_saves_produce_one_bundle_no_temp_leftovers", func(t *testing.T) {
		s, call := newcomer(t)
		id := s.ordered(t, call)
		s.finished(t, id)
		h := s.Handler()
		var wg sync.WaitGroup
		codes := make([]int, 2)
		saved := make([]string, 2)
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				rec := do(t, h, "POST", "/api/first-run/save", map[string]any{}, nil)
				codes[idx] = rec.Code
				var v firstRunView
				_ = json.Unmarshal(rec.Body.Bytes(), &v)
				saved[idx] = v.Saved
			}(i)
		}
		wg.Wait()
		if codes[0] != 200 || codes[1] != 200 {
			t.Fatalf("concurrent save codes: %v", codes)
		}
		if saved[0] == "" || saved[0] != saved[1] {
			t.Fatalf("concurrent save produced different files: %v", saved)
		}
		entries, err := os.ReadDir(videosFolder())
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".tmp") || strings.HasSuffix(e.Name(), ".part") {
				t.Errorf("leftover temp file in export dir: %s", e.Name())
			}
		}
	})

	t.Run("low_disk_refuses_cleanly", func(t *testing.T) {
		orig := freeBytesFunc
		freeBytesFunc = func(string) (uint64, error) { return 1024, nil }
		t.Cleanup(func() { freeBytesFunc = orig })

		s, call := newcomer(t)
		id := s.ordered(t, call)
		s.finished(t, id)
		call("POST", "/save", map[string]any{}, 409)
		if entries, err := os.ReadDir(videosFolder()); err == nil {
			for _, e := range entries {
				t.Errorf("unexpected file written on low disk: %s", e.Name())
			}
		}
	})

	t.Run("saved_files_survive_server_restart", func(t *testing.T) {
		s, call := newcomer(t)
		id := s.ordered(t, call)
		s.finished(t, id)
		first := call("POST", "/save", map[string]any{}, 200)
		// Reopen a new Server instance against the exact same SQLite DB and env.
		reopened, err := New(Options{
			Root:    s.opts.Root,
			EnvPath: s.opts.EnvPath,
			Store:   s.opts.Store,
			Version: "test",
		})
		if err != nil {
			t.Fatal(err)
		}
		rec := do(t, reopened.Handler(), "GET", "/api/first-run", nil, nil)
		if rec.Code != 200 {
			t.Fatalf("reopened GET /api/first-run: %d %s", rec.Code, rec.Body)
		}
		var after firstRunView
		if err := json.Unmarshal(rec.Body.Bytes(), &after); err != nil {
			t.Fatal(err)
		}
		if after.Saved != first.Saved || len(after.SavedFiles) != 4 {
			t.Fatalf("lost export state across restart: saved=%q files=%+v", after.Saved, after.SavedFiles)
		}
	})
}
