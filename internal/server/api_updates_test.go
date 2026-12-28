package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/backup"
	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/pipeline"
	"farms/internal/scheduler"
	"farms/internal/update"
)

func journal(t *testing.T, root string, j update.Journal) {
	t.Helper()
	raw, _ := json.Marshal(j)
	name := filepath.Join(root, update.Folder, "journal.json")
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func updates(t *testing.T, s *Server, method, path string, status int) updatesView {
	t.Helper()
	var body any
	if method == http.MethodPost {
		body = map[string]string{}
	}
	rec := do(t, s.Handler(), method, "/api/updates"+path, body, nil)
	if rec.Code != status {
		t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
	}
	var v updatesView
	_ = json.Unmarshal(rec.Body.Bytes(), &v)
	return v
}

func waitPause(t *testing.T, s *Server, why string, ok func(quietView) bool) {
	t.Helper()
	for until := time.Now().Add(10 * time.Second); !ok(s.quiet.view()); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(until) {
			t.Fatalf("%s: %+v", why, s.quiet.view())
		}
	}
}

func work(ctx context.Context, end <-chan struct{}) (*pipeline.RunSummary, string, error) {
	select {
	case <-end:
	case <-ctx.Done():
	}
	return nil, "", ctx.Err()
}

func TestPauseWaitsForWorkAndTakesNoNew(t *testing.T) {
	s, _, root := newTestServer(t)
	updates(t, s, "POST", "/pause", http.StatusConflict) // nothing is prepared
	journal(t, root, update.Journal{Kind: update.KindUpdate, To: "9.9.9", Phase: update.Ready})
	if v := updates(t, s, "GET", "", http.StatusOK); v.Prepared == nil || v.Prepared.Version != "9.9.9" || v.Last != nil {
		t.Fatalf("готове оновлення не показано: %+v", v)
	}
	end := make(chan struct{})
	job := func(ctx context.Context) (*pipeline.RunSummary, string, error) { return work(ctx, end) }
	if _, err := s.startJob("run", true, job); err != nil {
		t.Fatal(err)
	}
	updates(t, s, "POST", "/pause", http.StatusOK)
	waitPause(t, s, "роботу не названо", func(q quietView) bool { return q.On && !q.Armed && q.Waits != "" })
	close(end) // the work ends by itself
	waitPause(t, s, "пауза не настала", func(q quietView) bool { return q.Armed && q.Waits == "" })
	if _, err := s.startJob("run", true, job); err == nil {
		t.Fatal("на паузі почалася нова робота")
	}
	for _, l := range s.workLocks(true) {
		if lock, err := db.AcquireDaemonLock(l[0]); err == nil {
			_ = lock.Release()
			t.Fatalf("інший процес міг почати: %s", l[1])
		}
	}
	updates(t, s, "POST", "/pause", http.StatusOK) // a second press changes nothing
	if v := updates(t, s, "POST", "/resume", http.StatusOK); v.Pause.On || v.Prepared == nil {
		t.Fatalf("після скасування: %+v", v)
	}
	if _, err := s.startJob("run", true, job); err != nil {
		t.Fatal("ферма не працює після скасування:", err)
	}
	s.run.wait()
}

func TestPauseEndsWhenNobodyComes(t *testing.T) {
	was := armedFor
	armedFor = 50 * time.Millisecond
	t.Cleanup(func() { armedFor = was })
	s, _, _ := newTestServer(t)
	if err := s.pause(); err != nil {
		t.Fatal(err)
	}
	waitPause(t, s, "пауза не скінчилася", func(q quietView) bool { return !q.On })
	s.quiet.mu.Lock()
	ended := s.quiet.ended
	s.quiet.mu.Unlock()
	<-ended
	free, err := s.calmNow(context.Background())
	if err != nil {
		t.Fatal("замки не повернуто:", err)
	}
	free()
}

// A version that still proves itself shows the farm, changes nothing and begins to work only when it is accepted.
func TestHeldVersionOnlyShows(t *testing.T) {
	_, store, root := newTestServer(t)
	journal(t, root, update.Journal{Kind: update.KindUpdate, From: "1", To: "2", Phase: update.Verify})
	s, err := New(Options{Root: root, EnvPath: filepath.Join(root, ".env"), Store: store, LockPath: filepath.Join(root, "data", "factory.lock")})
	if err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	if rec := do(t, h, "GET", "/api/publications", nil, nil); rec.Code != http.StatusOK {
		t.Fatalf("проєкти не читаються: %d", rec.Code)
	}
	if rec := do(t, h, "POST", "/api/brands", map[string]string{"slug": "x"}, nil); rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("неприйнята версія пише: %d %s", rec.Code, rec.Body)
	}
	if !update.Held(root) || !s.held.Load() {
		t.Fatal("версію прийнято без перевірки")
	}
	journal(t, root, update.Journal{Kind: update.KindUpdate, From: "1", To: "2", Phase: update.Done})
	ctx, cancel := context.WithCancel(context.Background())
	stop := s.startProven(ctx)
	for until := time.Now().Add(10 * time.Second); s.held.Load(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(until) {
			t.Fatal("прийнята версія не працює")
		}
	}
	cancel()
	stop()
	if rec := do(t, h, "POST", "/api/brands", map[string]string{"slug": "x"}, nil); rec.Code == http.StatusServiceUnavailable {
		t.Fatal("прийнята версія відмовляє")
	}
	if v := updates(t, s, "GET", "", http.StatusOK); v.Last == nil || v.Last.To != "2" {
		t.Fatalf("історію не показано: %+v", v)
	}
}

// A checkout is built by its developer, so the route of a buyer answers with a reason there.
func TestUpdatesRefuseWhatTheyCannotTake(t *testing.T) {
	s, _, root := newTestServer(t)
	v := updates(t, s, "GET", "", http.StatusOK)
	if v.Managed || v.Online || v.Offer != nil || v.Prepared != nil || v.Last != nil {
		t.Fatalf("чиста ферма: %+v", v)
	}
	updates(t, s, "POST", "/check", http.StatusConflict)
	updates(t, s, "POST", "/prepare", http.StatusConflict)
	updates(t, s, "POST", "/back", http.StatusConflict)
	s.updates.Program = root
	send := func(body []byte, size int64) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/api/updates/file", bytes.NewReader(body))
		req.Host, req.ContentLength = "127.0.0.1:8080", size
		req.Header.Set("X-Factory-UI", "1")
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		return rec
	}
	if rec := send([]byte("це не оновлення"), 15); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("сторонній файл: %d %s", rec.Code, rec.Body)
	}
	if rec := send(nil, updateFile+1); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("завеликий файл: %d", rec.Code)
	}
	if left, _ := filepath.Glob(filepath.Join(root, "updates", "*.part")); len(left) > 0 {
		t.Fatal("лишилися уривки:", left)
	}
}

// A restored queue may name posts that have gone out since the copy, and its sessions may live on another computer.
func TestRestoreStopsAutopilotAndAsksToLogIn(t *testing.T) {
	s, store, root := newTestServer(t)
	h := s.Handler()
	var brand db.Brand
	rec := do(t, h, "POST", "/api/brands", map[string]any{"slug": "one", "name": "One", "niche": "tech", "language": "en-US", "market_country": "US", "target_timezone": "America/New_York"}, nil)
	if _ = json.Unmarshal(rec.Body.Bytes(), &brand); brand.ID == "" {
		t.Fatal(rec.Body)
	}
	if rec := do(t, h, "POST", "/api/accounts", map[string]any{"brand_id": brand.ID, "platform": "youtube", "handle": "@one"}, nil); rec.Code != http.StatusCreated {
		t.Fatal(rec.Body)
	}
	if _, err := store.Writer().Exec(`UPDATE platform_accounts SET publish_mode='camoufox', session_status='ACTIVE'`); err != nil {
		t.Fatal(err)
	}
	copied, err := backup.Create(context.Background(), store, root, 5)
	if err != nil {
		t.Fatal(err)
	}
	s.loop = scheduler.New(pipeline.PassOptions{Store: store}, config.Growth{Persist: true}, nil)
	if err := s.setAutopilot(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	body := map[string]string{"name": filepath.Base(copied)}
	free, err := s.calmNow(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.startJob("run", true, nil); err == nil {
		t.Fatal("під час відновлення почалася робота")
	}
	free()
	rec = do(t, h, "POST", "/api/maintenance/backup/restore", body, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Автопілот вимкнено") || !strings.Contains(rec.Body.String(), "Увійдіть знову") {
		t.Fatalf("відновлення: %d %s", rec.Code, rec.Body)
	}
	var status string
	if err := store.Reader().QueryRow(`SELECT session_status FROM platform_accounts`).Scan(&status); err != nil || status == "ACTIVE" {
		t.Fatalf("сеанс без профілю: %s %v", status, err)
	}
	if v, _, err := store.GetRuntimeState(context.Background(), "autopilot_enabled"); err != nil || v != "false" {
		t.Fatalf("автопілот після відновлення: %s %v", v, err)
	}
}
