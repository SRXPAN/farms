package server

import (
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// The present version cannot be copied while another program holds one of its files. Nothing may take its place then,
// and the author must not be told that a copy exists.
func TestRevisionNeedsACopyOfThePresentOne(t *testing.T) {
	b := newRevBench(t)
	id := b.video(b.brand("one"), 1)
	b.render(id, "first")
	rev := b.keep(id)
	b.render(id, "second!")
	for _, name := range []string{"video.mp4", "cover.jpg", "subs.ass", "narration.wav"} {
		path, err := syscall.UTF16PtrFromString(filepath.Join(b.work(id), name))
		if err != nil {
			t.Fatal(err)
		}
		held, err := syscall.CreateFile(path, syscall.GENERIC_READ, 0, nil, syscall.OPEN_EXISTING, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		got := b.restore(id, rev, b.list(id).Seen, 409)
		snap := do(t, b.h, "POST", "/api/variants/"+id+"/revisions/snapshot", map[string]string{}, nil)
		_ = syscall.CloseHandle(held)
		if !strings.Contains(got, errRevisionKeep.Error()) || snap.Code != 409 {
			t.Fatal(name, got, snap.Code, snap.Body)
		}
		b.holds(id, "second!", "READY")
		if n := len(b.list(id).Revisions); n != 1 {
			t.Fatal("неповну копію показано в історії", name, n)
		}
	}
	b.restore(id, rev, b.list(id).Seen, 200)
	b.holds(id, "first", "REVIEW_BUFFER")
}
