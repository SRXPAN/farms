package server

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestOnlyTheLastVersionsStay(t *testing.T) {
	b := newRevBench(t)
	id := b.video(b.brand("prune"), 1)
	var ids []string
	for i := range maxRevisions + 3 {
		b.render(id, fmt.Sprintf("w%02d", i))
		rec, _, err := b.s.keepRevision(t.Context(), id, "Автор", "крок")
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, rec.ID)
	}
	home := b.s.variantRevDir(id)
	old, fresh, foreign := filepath.Join(home, "new-old"), filepath.Join(home, "new-fresh"), filepath.Join(home, "notes")
	for _, dir := range []string{old, fresh, foreign} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	past := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(old, past, past); err != nil {
		t.Fatal(err)
	}
	if err := b.s.pruneRevisions(id, time.Now()); err != nil {
		t.Fatal(err)
	}
	kept, err := b.s.revisions(id)
	if err != nil || len(kept) != maxRevisions || kept[0].ID != ids[len(ids)-1] || kept[maxRevisions-1].ID != ids[3] {
		t.Fatalf("%d versions stay, the newest %s of %v (%v)", len(kept), kept[0].ID, ids, err)
	}
	for path, want := range map[string]bool{old: false, fresh: true, foreign: true} {
		if _, err := os.Stat(path); (err == nil) != want {
			t.Errorf("%s stays: %v", filepath.Base(path), err == nil)
		}
	}
	b.holds(id, fmt.Sprintf("w%02d", maxRevisions+2), "READY")
}
