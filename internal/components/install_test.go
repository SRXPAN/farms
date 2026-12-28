package components

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestInstallFromTheFirstByteToTheLast(t *testing.T) {
	s, root := newShop(t), filepath.Join(t.TempDir(), "Моя ферма")
	m := testManager(t, root, tool(s, t, "1", "one"), voice(s, 4096))
	plan, err := m.PlanFor([]string{"tool", "voice"}, false)
	if err != nil || len(plan.Order) != 2 || plan.Download <= 4096 || !plan.Fits {
		t.Fatalf("%+v %v", plan, err)
	}
	if m.Complete() {
		t.Fatal("nothing is installed yet")
	}
	if job := do(t, m, false, "tool", "voice"); job.Error != "" || job.Done != job.Total || job.Phases["tool"] != PhaseReady {
		t.Fatalf("%+v", job)
	}
	if raw, _ := os.ReadFile(filepath.Join(root, "tools", "tool", "tool.exe")); string(raw) != "one" {
		t.Fatalf("%q", raw)
	}
	if !m.Complete() {
		t.Fatal(m.Items())
	}
	if _, err := os.Stat(m.downloads()); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the archives must not stay on the disk")
	}
	if err := m.Start([]string{"tool"}, false); err == nil {
		t.Fatal("an installed part is not fetched again")
	}
	again := testManager(t, root, m.catalog.Components...) // a restart of the program
	if !again.Complete() {
		t.Fatal(again.Items())
	}
}

func TestABrokenLineGoesOnFromTheSameByte(t *testing.T) {
	s, root := newShop(t), t.TempDir()
	c := voice(s, 900_000)
	m := testManager(t, root, c)
	s.cut.Store(400_000)
	if job := do(t, m, false, "voice"); job.Error != "" {
		t.Fatal(job.Error)
	}
	if n := s.asked.Load(); n != 3 {
		t.Fatalf("900 KB in pieces of 400 take 3 answers, not %d", n)
	}
}

func TestAStoppedDownloadWaitsOnTheDisk(t *testing.T) {
	s, root := newShop(t), t.TempDir()
	c := voice(s, 900_000)
	m := testManager(t, root, c)
	s.cut.Store(300_000)
	m.loader.pause = func(int) time.Duration { m.Cancel(); return time.Minute }
	if job := do(t, m, false, "voice"); !job.Canceled || job.Error != "" {
		t.Fatalf("%+v", job)
	}
	m = testManager(t, root, c) // the program was closed and opened again
	if kept := m.Items()[0].Kept; kept < 100_000 || kept > 300_000 {
		t.Fatalf("kept %d", kept)
	}
	plan, _ := m.PlanFor([]string{"voice"}, false)
	if plan.Download >= 900_000 {
		t.Fatalf("the plan ignores what is on the disk: %d", plan.Download)
	}
	s.cut.Store(0)
	s.asked.Store(0)
	if job := do(t, m, false, "voice"); job.Error != "" || s.asked.Load() != 1 {
		t.Fatalf("%+v, %d requests", job, s.asked.Load())
	}
}

func TestAServerWithoutRangesStartsOver(t *testing.T) {
	s, root := newShop(t), t.TempDir()
	c := voice(s, 80_000)
	m := testManager(t, root, c)
	if err := os.MkdirAll(m.downloads(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.loader.ready(c.Files[0])+".part", bytes.Repeat([]byte("voice567"), 5000), 0o644); err != nil {
		t.Fatal(err)
	}
	s.whole.Store(true)
	if job := do(t, m, false, "voice"); job.Error != "" {
		t.Fatal(job.Error)
	}
}

func TestADamagedFileIsNeverUsed(t *testing.T) {
	s, root := newShop(t), t.TempDir()
	m := testManager(t, root, voice(s, 4096))
	s.spoil.Store(true)
	job := do(t, m, false, "voice")
	if !strings.Contains(job.Error, "не збігається") || job.ErrorID != "voice" {
		t.Fatalf("%+v", job)
	}
	if left, _ := filepath.Glob(filepath.Join(m.downloads(), "*")); len(left) != 0 {
		t.Fatal(left)
	}
	if _, err := os.Stat(filepath.Join(root, "tools", "models", "piper", "v.onnx")); err == nil {
		t.Fatal("a file with another SHA-256 reached its place")
	}
	s.spoil.Store(false)
	if job := do(t, m, false, "voice"); job.Error != "" {
		t.Fatal(job.Error)
	}
}

func TestNoNetworkAndNoFile(t *testing.T) {
	s, root := newShop(t), t.TempDir()
	c := voice(s, 4096)
	m := testManager(t, root, c)
	delete(s.files, "/v.onnx")
	if job := do(t, m, false, "voice"); !strings.Contains(job.Error, "404") || s.asked.Load() != 1 {
		t.Fatalf("a missing file is not asked for again: %+v, %d", job, s.asked.Load())
	}
	s.Close()
	if job := do(t, m, false, "voice"); !strings.Contains(job.Error, "немає з’єднання") {
		t.Fatalf("%+v", job)
	}
}

func TestASilentServerIsABrokenLine(t *testing.T) {
	root, hold := t.TempDir(), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("begin"))
		w.(http.Flusher).Flush()
		<-hold
	}))
	defer srv.Close()
	defer close(hold)
	d := newDownloader(root)
	d.stall, d.tries, d.pause = 50*time.Millisecond, 2, func(int) time.Duration { return 0 }
	_, err := d.fetch(t.Context(), File{URL: srv.URL, SHA256: strings.Repeat("a", 64), Size: 100}, func(int64) {})
	if !errors.Is(err, ErrOffline) || !strings.Contains(err.Error(), "замовк") {
		t.Fatal(err)
	}
}

func TestALittleDiskStopsBeforeTheDownload(t *testing.T) {
	s, root := newShop(t), t.TempDir()
	m := testManager(t, root, voice(s, 4096))
	m.free = func(string) (uint64, error) { return spare, nil }
	err := m.Start([]string{"voice"}, false)
	if !errors.Is(err, ErrNoSpace) || !strings.Contains(err.Error(), "вільно 1.0 ГБ") || s.asked.Load() != 0 {
		t.Fatalf("%v, %d requests", err, s.asked.Load())
	}
	if m.Status().Running {
		t.Fatal("nothing may run")
	}
}

func TestRepairOfOnePart(t *testing.T) {
	s, root := newShop(t), t.TempDir()
	m := testManager(t, root, tool(s, t, "1", "one"), voice(s, 4096))
	do(t, m, false, "tool", "voice")
	other := filepath.Join(root, "tools", "models", "piper", "v.onnx")
	before, _ := os.Stat(other)
	exe := filepath.Join(root, "tools", "tool", "tool.exe")
	if err := os.WriteFile(exe, []byte("bad"), 0o644); err != nil { // the same size
		t.Fatal(err)
	}
	if m.Refresh(false); !m.Complete() {
		t.Fatal("the quick look compares sizes only")
	}
	if item, err := m.Verify("tool"); err != nil || item.Condition != Broken || !strings.Contains(item.Detail, "tool.exe") {
		t.Fatalf("%+v %v", item, err)
	}
	if m.Complete() {
		t.Fatal("a damaged part is not ready")
	}
	if job := do(t, m, true, "tool"); job.Error != "" || len(job.Order) != 1 {
		t.Fatalf("%+v", job)
	}
	if raw, _ := os.ReadFile(exe); string(raw) != "one" {
		t.Fatalf("%q", raw)
	}
	if after, _ := os.Stat(other); !after.ModTime().Equal(before.ModTime()) {
		t.Fatal("the repair of one part touched another")
	}
	if err := os.Remove(other); err != nil {
		t.Fatal(err)
	}
	if m.Refresh(false); m.Complete() {
		t.Fatal("a lost file is seen at once")
	}
}

func TestAFailedUpdateKeepsTheOldPart(t *testing.T) {
	s, root := newShop(t), t.TempDir()
	do(t, testManager(t, root, tool(s, t, "1", "one")), false, "tool")
	next := tool(s, t, "2", "two")
	next.Files[0].Pick = map[string]string{"pkg/bin/other.exe": "tool.exe"}
	m := testManager(t, root, next)
	if got := m.Items()[0].Condition; got != Outdated {
		t.Fatal(got)
	}
	if job := do(t, m, false, "tool"); !strings.Contains(job.Error, "немає потрібних файлів") {
		t.Fatalf("%+v", job)
	}
	exe := filepath.Join(root, "tools", "tool", "tool.exe")
	if raw, _ := os.ReadFile(exe); string(raw) != "one" {
		t.Fatalf("%q", raw)
	}
	held, err := os.Open(exe) // the farm is working with the program right now
	if err != nil {
		t.Fatal(err)
	}
	m = testManager(t, root, tool(s, t, "2", "two"))
	job := do(t, m, false, "tool")
	_ = held.Close()
	if job.Error == "" { // not Windows: an open file does not hold its folder
		return
	}
	if raw, _ := os.ReadFile(exe); string(raw) != "one" || !strings.Contains(job.Error, "використовує інша робота") {
		t.Fatalf("%q %+v", raw, job)
	}
	if job := do(t, m, false, "tool"); job.Error != "" {
		t.Fatal(job.Error)
	}
	if raw, _ := os.ReadFile(exe); string(raw) != "two" {
		t.Fatalf("%q", raw)
	}
}

func TestAPowerCutBetweenTheTwoRenames(t *testing.T) {
	s, root := newShop(t), t.TempDir()
	c := tool(s, t, "1", "one")
	do(t, testManager(t, root, c), false, "tool")
	target := filepath.Join(root, "tools", "tool")
	if err := os.Rename(target, target+".old"); err != nil {
		t.Fatal(err)
	}
	if m := testManager(t, root, c); m.Items()[0].Condition != Ready {
		t.Fatal(m.Items())
	}
}

func TestTwoInstallersDoNotMeet(t *testing.T) {
	s, root := newShop(t), t.TempDir()
	m := testManager(t, root, voice(s, 4096))
	lock, err := m.lock()
	if err != nil {
		t.Fatal(err)
	}
	if err := testManager(t, root, voice(s, 4096)).Start([]string{"voice"}, false); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
	_ = lock.Release()
}
