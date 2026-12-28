package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/config"
	"farms/internal/editorial"
	"farms/internal/pipeline"
	"farms/internal/sanity"
)

// newcomer is the farm of a person who has connected nothing. Files go to a home folder of the test.
func newcomer(t *testing.T) (*Server, func(method, path string, body any, status int) firstRunView) {
	t.Helper()
	for _, k := range []string{"LLM_PROVIDER", "LLM_MODEL", "LLM_API_KEY", "LLM_BASE_URL", "TTS_PROVIDER"} {
		t.Setenv(k, "")
	}
	t.Setenv("USERPROFILE", t.TempDir())
	s, _, root := newTestServer(t)
	example, err := os.ReadFile(filepath.Join("..", "..", ".env.example"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.opts.EnvPath, example, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "config")); err != nil {
		if err := os.CopyFS(filepath.Join(root, "config"), os.DirFS(filepath.Join("..", "..", "config"))); err != nil {
			t.Fatal(err)
		}
	}
	h := s.Handler()
	return s, func(method, path string, body any, status int) (v firstRunView) {
		t.Helper()
		rec := do(t, h, method, "/api/first-run"+path, body, nil)
		if rec.Code != status {
			t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &v)
		return v
	}
}

// Every closed window is followed by the same step, and no step makes a second brand or video.
func TestFirstRunContinues(t *testing.T) {
	s, call := newcomer(t)
	if _, err := s.passOptions(true, false); err == nil {
		t.Fatal("the farm of the test has a text model")
	}
	if v := call("GET", "", nil, 200); v.Step != "pc" || v.Started || len(v.Voices) != 7 {
		t.Fatalf("%+v", v)
	}
	if v := call("PUT", "", map[string]any{"pc_seen": true}, 200); v.Step != "brand" || !v.Started {
		t.Fatal(v.Step)
	}
	call("POST", "/brand", map[string]any{"name": " ", "language": "uk-UA"}, 400)
	call("POST", "/brand", map[string]any{"name": "Кухня", "language": "xx"}, 400)
	first := call("POST", "/brand", map[string]any{"name": "Кухня", "language": "uk-UA"}, 200)
	again := call("POST", "/brand", map[string]any{"name": " кухня ", "language": "uk-UA"}, 200)
	brands, _ := s.opts.Store.ListBrands(context.Background())
	if first.Brand == "" || first.Brand != again.Brand || len(brands) != 1 || again.Step != "material" || again.Language != "uk-UA" {
		t.Fatal(first.Brand, again.Brand, len(brands), again.Step)
	}
	if p, err := s.opts.Store.PolicyFor(context.Background(), first.Brand, ""); err == nil && p.Approve == "qc_pass" {
		t.Error("a new brand publishes by itself")
	}
	sample := firstRunSample("uk-UA")
	call("PUT", "", map[string]any{"title": sample[0], "text": sample[1]}, 200)
	call("PUT", "", map[string]any{"shots": []string{"shot_stranger"}}, 400)
	if v := call("GET", "", nil, 200); v.Title != sample[0] || v.Text != sample[1] || v.Step != "material" {
		t.Fatal("the typed text is lost")
	}
	// The brand is gone: the wizard asks for another one and keeps the words.
	if _, err := s.opts.Store.Writer().Exec("PRAGMA foreign_keys=OFF; DELETE FROM brands"); err != nil {
		t.Fatal(err)
	}
	if v := call("GET", "", nil, 200); v.Step != "brand" || v.Text != sample[1] {
		t.Fatalf("%+v", v)
	}
	if v := call("PUT", "", map[string]any{"hidden": true}, 200); !v.Hidden {
		t.Error("the wizard cannot be skipped")
	}
}

func (s *Server) finished(t *testing.T, id string) string {
	t.Helper()
	dir := filepath.Join(s.opts.Root, "temp", "x")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"video.mp4": "film", "cover.jpg": "cover", "subs.srt": "1\n00:00:00,000 --> 00:00:01,000\nHi\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.opts.Store.Writer().Exec("UPDATE variants SET status='REVIEW_BUFFER',video_path=?,cover_path=?,duration_sec=31 WHERE id=?",
		filepath.Join(dir, "video.mp4"), filepath.Join(dir, "cover.jpg"), id); err != nil {
		t.Fatal(err)
	}
	return dir
}

func (s *Server) ordered(t *testing.T, call func(string, string, any, int) firstRunView) string {
	t.Helper()
	ctx := context.Background()
	call("PUT", "", map[string]any{"pc_seen": true}, 200)
	call("POST", "/brand", map[string]any{"name": "Kitchen", "language": "en-US"}, 200)
	sample := firstRunSample("en-US")
	call("PUT", "", map[string]any{"title": "Calm: morning?", "text": sample[1]}, 200)
	d, err := s.firstRunChange(ctx, func(d *firstRunDoc) error {
		if err := s.firstRunTopicOf(ctx, d); err != nil {
			return err
		}
		opts, err := s.optionsFor(ownScript)
		if err != nil {
			return err
		}
		d.Variant, err = pipeline.SaveOwn(ctx, opts, s.firstRunMaterial(*d))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return d.Variant
}

func TestFirstRunSavesTheFile(t *testing.T) {
	s, call := newcomer(t)
	id := s.ordered(t, call)
	call("POST", "/save", map[string]any{}, 409)
	call("POST", "/show", map[string]any{}, 409)
	s.finished(t, id)
	if v := call("GET", "", nil, 200); v.Step != "result" || v.Video.State != "ready" || v.Video.Bytes != 4 || v.Video.Sec != 31 {
		t.Fatalf("%+v", v.Video)
	}
	first := call("POST", "/save", map[string]any{}, 200)
	if first.Step != "save" || filepath.Base(first.Saved) != "Calm morning.mp4" || filepath.Dir(first.Saved) != videosFolder() {
		t.Fatal(first.Step, first.Saved)
	}
	for _, ext := range []string{".srt", ".jpg", ".txt"} {
		if _, err := os.Stat(strings.TrimSuffix(first.Saved, ".mp4") + ext); err != nil {
			t.Error(err)
		}
	}
	if again := call("POST", "/save", map[string]any{}, 200); again.Saved != first.Saved {
		t.Error("the same video was saved twice:", again.Saved)
	}
	if err := os.WriteFile(first.Saved, []byte("a file of the person"), 0o600); err != nil {
		t.Fatal(err)
	}
	next := call("POST", "/save", map[string]any{}, 200)
	kept, _ := os.ReadFile(first.Saved)
	if filepath.Base(next.Saved) != "Calm morning (2).mp4" || string(kept) != "a file of the person" {
		t.Error("a file of the person was overwritten:", next.Saved)
	}
	shown := ""
	s.desk.show = func(file string) { shown = file }
	call("POST", "/show", map[string]any{}, 200)
	if shown != next.Saved {
		t.Error("another file is shown:", shown)
	}
	if v, err := s.opts.Store.GetVariantView(context.Background(), id); err != nil || v.Status != "REVIEW_BUFFER" {
		t.Error("saving must not approve the video:", v.Status, err)
	}
	// Another video begins clean and keeps the brand.
	if v := call("PUT", "", map[string]any{"restart": true}, 200); v.Step != "material" || v.Text != "" || v.Brand == "" || !v.Done {
		t.Fatalf("%+v", v)
	}
}

func TestFirstRunFolder(t *testing.T) {
	s, call := newcomer(t)
	id := s.ordered(t, call)
	s.finished(t, id)
	folder := filepath.Join(t.TempDir(), "мої відео")
	s.desk.choose = func(_ context.Context, ask pickAsk) (string, error) { return folder, nil }
	if v := call("POST", "/folder", map[string]any{}, 200); v.Target != folder {
		t.Fatal(v.Target)
	}
	s.desk.choose = func(context.Context, pickAsk) (string, error) { return "", nil } // the window was closed
	if v := call("POST", "/folder", map[string]any{}, 200); v.Target != folder {
		t.Error("a closed window has changed the folder")
	}
	if v := call("POST", "/save", map[string]any{}, 200); filepath.Dir(v.Saved) != folder {
		t.Error(v.Saved)
	}
	blocked := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocked, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s.desk.choose = func(context.Context, pickAsk) (string, error) { return filepath.Join(blocked, "in"), nil }
	call("POST", "/folder", map[string]any{}, 200)
	call("POST", "/save", map[string]any{}, 409)
}

// A failure is remembered with its reason, a stop is not a failure, and both leave the same video to go on with.
func TestFirstRunFailsAndStops(t *testing.T) {
	s, call := newcomer(t)
	id := s.ordered(t, call)
	wait := func() {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); s.run.isRunning(); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("the job hangs")
			}
		}
	}
	// The farm of the test has no voice adapter.
	if v := call("POST", "/make", map[string]any{}, 202); v.Variant != id {
		t.Fatal("another video was made", v.Variant)
	}
	wait()
	v := call("GET", "", nil, 200)
	if v.Video == nil || v.Video.State != "failed" || v.Video.Reason == "" || v.Step != "result" || v.Variant != id {
		t.Fatalf("%+v %+v", v, v.Video)
	}
	started := make(chan struct{})
	if _, err := s.startJob("Кадрівка "+id, false, func(ctx context.Context) (*pipeline.RunSummary, string, error) {
		if _, err := s.opts.Store.Writer().Exec("UPDATE variants SET status='RENDERING',worker_boot_id='run-1',locked_at='2026-01-01T00:00:00Z' WHERE id=?", id); err != nil {
			t.Error(err)
		}
		close(started)
		<-ctx.Done()
		return nil, "", errors.New("context canceled")
	}); err != nil {
		t.Fatal(err)
	}
	<-started
	if v := call("GET", "", nil, 200); v.Video.State != "working" {
		t.Error(v.Video.State)
	}
	if rec := do(t, s.Handler(), "POST", "/api/run/stop", map[string]any{}, nil); rec.Code != http.StatusAccepted {
		t.Fatal(rec.Code, rec.Body)
	}
	wait()
	run := s.run.snapshot()
	row, err := s.opts.Store.GetVariantView(context.Background(), id)
	if err != nil || run.Error != "" || !run.Stopped || row.Status != "MUTATED" {
		t.Errorf("%+v %s %v", run, row.Status, err)
	}
	if rec := do(t, s.Handler(), "POST", "/api/run/stop", map[string]any{}, nil); rec.Code != http.StatusConflict {
		t.Error("nothing runs", rec.Code)
	}
}

// An upload to a platform is never cut in the middle: nobody would know whether the post is online.
func TestPublishingCannotBeStopped(t *testing.T) {
	s, _, _ := newTestServer(t)
	free := make(chan struct{})
	for _, kind := range []string{"Camoufox · tiktok", "Run", "Джерела"} {
		if stoppable(kind) {
			t.Error(kind)
		}
	}
	if _, err := s.startJob("Camoufox · tiktok", false, func(ctx context.Context) (*pipeline.RunSummary, string, error) {
		<-free
		return nil, "", ctx.Err()
	}); err != nil {
		t.Fatal(err)
	}
	rec := do(t, s.Handler(), "POST", "/api/run/stop", map[string]any{}, nil)
	close(free)
	s.run.wait()
	if rec.Code != http.StatusConflict || s.run.snapshot().Error != "" {
		t.Error(rec.Code, s.run.snapshot().Error)
	}
}

// The demonstration of every offered language fits the length and passes the check of its language.
func TestFirstRunSamples(t *testing.T) {
	gate, err := sanity.LoadDir(filepath.Join("..", "..", "config"))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range firstRunMarkets() {
		sample, words := firstRunSample(m.Locale), 0
		for _, line := range editorial.Sentences(sample[1]) {
			words += len(strings.Fields(line))
		}
		if limits := ownWords(m.Locale); sample[0] == "" || words < limits[0]+5 || words > limits[1] {
			t.Error(m.Locale, words, limits)
		}
		if _, err := gate.SanitizeAndCheck(sample[1], sanity.CheckOptions{Language: m.Locale}); err != nil {
			t.Error(m.Locale, err)
		}
		if pipeline.OwnVoice(t.TempDir(), config.Config{TTSProvider: "local"}, m.Locale) != "" {
			t.Error("a voice that is not installed")
		}
	}
}

func TestSafeFileName(t *testing.T) {
	for title, want := range map[string]string{"Хліб: 5 хвилин?": "Хліб 5 хвилин", `a\b/c..`: "a b c", "  ..  ": "Відео ", "con": "Відео ", "LPT1.x": "Відео ", "Compost": "Compost",
		strings.Repeat("я", 200): strings.Repeat("я", 80)} {
		if got := safeFileName(title); !strings.HasPrefix(got, want) || strings.ContainsAny(got, `<>:"/\|?*`) {
			t.Errorf("%q: %q", title, got)
		}
	}
}
