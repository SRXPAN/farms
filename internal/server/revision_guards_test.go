package server

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The copy of a version takes seconds. A montage that ends meanwhile makes a mixture of two versions: it is not kept.
func TestAVersionChangedDuringTheCopyIsNotKept(t *testing.T) {
	b := newRevBench(t)
	id := b.video(b.brand("one"), 1)
	b.render(id, "first")
	defer func(was func()) { revisionCopied = was }(revisionCopied)
	for _, change := range []string{"updated_at='2099-01-01T00:00:00Z'", "script_json='{}'", "video_path='temp/other.mp4'", "cover_path='temp/other.jpg'"} {
		revisionCopied = func() { b.exec("UPDATE variants SET "+change+" WHERE id=?", id) }
		rec := do(t, b.h, "POST", "/api/variants/"+id+"/revisions/snapshot", map[string]string{}, nil)
		if left, _ := os.ReadDir(b.s.variantRevDir(id)); rec.Code != http.StatusConflict || len(left) != 0 {
			t.Errorf("%s: %d, лишилося %d", change, rec.Code, len(left))
		}
		revisionCopied = func() {}
		b.render(id, "first")
	}
	b.keep(id)
}

// The description of a kept version lies on the disk, where anything may be written. Only the known names are taken.
func TestAKeptVersionNamesOnlyItsOwnFiles(t *testing.T) {
	for _, name := range []string{"../outside.jpg", "extra.jpg"} {
		b := newRevBench(t)
		id := b.video(b.brand("one"), 1)
		b.render(id, "first")
		rev := b.keep(id)
		b.render(id, "second!")
		dir := filepath.Join(b.s.variantRevDir(id), rev)
		raw, err := os.ReadFile(filepath.Join(dir, "meta.json"))
		if err != nil {
			t.Fatal(err)
		}
		// The size and the fingerprint are right, only the name is foreign.
		if err := os.WriteFile(filepath.Join(dir, name), []byte("cover first"), 0o600); err != nil {
			t.Fatal(err)
		}
		changed := strings.Replace(string(raw), `"name":"cover.jpg"`, `"name":"`+name+`"`, 1)
		if changed == string(raw) || os.WriteFile(filepath.Join(dir, "meta.json"), []byte(changed), 0o600) != nil {
			t.Fatal("the description has not changed")
		}
		b.restore(id, rev, b.list(id).Seen, 409)
		b.holds(id, "second!", "READY")
	}
}

// A folder of another video that got here by hand does not put its film under this name.
func TestAKeptVersionBelongsToItsVideo(t *testing.T) {
	b := newRevBench(t)
	mine, other := b.video(b.brand("one"), 1), b.video(b.brand("two"), 2)
	b.render(mine, "mine")
	b.render(other, "foreign")
	rev := b.keep(other)
	if err := os.CopyFS(filepath.Join(b.s.variantRevDir(mine), rev), os.DirFS(filepath.Join(b.s.variantRevDir(other), rev))); err != nil {
		t.Fatal(err)
	}
	l := b.list(mine)
	if len(l.Revisions) != 0 {
		t.Fatal("чужа версія є у списку", l.Revisions)
	}
	b.restore(mine, rev, l.Seen, 409)
	b.holds(mine, "mine", "READY")
}
