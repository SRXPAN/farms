package artpack_test

import (
	"bytes"
	"errors"
	"farms/internal/artpack"
	"farms/internal/artpack/testkit"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestStrictArchive(t *testing.T) {
	p, d := testkit.Bolt(t, "../..")
	good := testkit.Archive(t, p, d, "")
	got, imgs, err := artpack.Read(good)
	if err != nil || got.Key() != p.Key() {
		t.Fatal(err)
	}
	root := t.TempDir()
	done := make(chan error, 2)
	for range 2 {
		go func() { done <- got.Save(root, imgs) }()
	}
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	reject := func(b []byte) {
		t.Helper()
		if _, _, err := artpack.Read(b); !errors.Is(err, artpack.ErrPack) || len(err.Error()) < 40 || strings.Contains(err.Error(), "secret") {
			t.Fatal("no clear refusal: ", err)
		}
	}
	for _, n := range []string{"../head.png", "C:/head.png", "HEAD.PNG", "pack.zip", "link.png", "run.py", "con.png", "extra.png", "head.png"} {
		reject(testkit.Archive(t, p, d, n))
	}
	reject(bytes.Replace(good, []byte("pack.json"), []byte("pack.exeX"), -1))
	reject(good[:len(good)/2])
	p.Origin.Proof = "secret_qa"
	reject(testkit.Archive(t, p, d, ""))
	p.Origin.Proof = "Fixture 07"
	p.Origin.Method = "generated"
	reject(testkit.Archive(t, p, d, ""))
	p.Origin.Method = "drawn"
	d["head.png"] = []byte("corrupt")
	reject(testkit.Archive(t, p, d, ""))
	p.Files[0].SHA = artpack.Hash(d["head.png"])
	p.Files[0].Size = len(d["head.png"])
	reject(testkit.Archive(t, p, d, ""))
	d["head.png"] = make([]byte, 12<<20+1)
	reject(testkit.Archive(t, p, d, ""))
	if err := got.Verify(root); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(artpack.Dir(root, got.Key()), "head.png"), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if got.Verify(root) == nil || got.Save(root, imgs) == nil {
		t.Fatal("silently replaced an immutable edition")
	}
}

// The gesture changes from scene to scene, the outfit does not, and an unfit layer is named.
func TestCasting(t *testing.T) {
	p, files := testkit.Bolt(t, "../..")
	if c := p.Coverage(files); c["expression"] != 2 || c["pose"] != 2 || c["outfit"] != 2 || c["prop"] != 1 || c["base"] != 0 {
		t.Fatal(c)
	}
	recoloured := testkit.Recolour(t, files["tie.png"])
	files["red.png"] = recoloured
	p.Files = append(p.Files, artpack.File{Name: "red.png", Role: "outfit", Poses: []string{"idle", "point"}, Tags: []string{"news"}, SHA: artpack.Hash(recoloured)})
	if c := p.Coverage(files); c["outfit"] != 2 {
		t.Fatal("a recoloured copy counted as new", c)
	}
	p.Files = append(p.Files, artpack.File{Name: "second.png", Role: "pose", Poses: []string{"point"}, Tags: []string{"myths"}})
	a := artpack.Scene{Pose: "point", Emotion: "curious", Show: "scheme"}
	picks := p.Choose("", []artpack.Scene{a, a, a, {Pose: "wave"}, {Pose: "hold", Prop: "lens"}})
	if picks[0].Pose == picks[1].Pose || picks[1].Pose == picks[2].Pose || picks[0].Expression != "ask.png" || picks[3].Fallback == "" || picks[4].Prop != "glass.png" || picks[0].Outfit != "tie.png" || picks[4].Outfit != picks[0].Outfit {
		t.Fatal(picks)
	}
	if got := p.Choose("myths", []artpack.Scene{a})[0].Pose; got != "second.png" {
		t.Fatal("the genre is ignored", got)
	}
	if got := p.Choose("news", []artpack.Scene{a, {Show: "shot", Pose: "wave"}})[0].Outfit; got != "red.png" {
		t.Fatal("the outfit of the genre is ignored", got)
	}
	a.Want = []string{"point.png", "stripe.png"}
	picks = p.Choose("myths", []artpack.Scene{a, a})
	if picks[0].Pose != "point.png" || picks[1].Pose != "point.png" || picks[1].Outfit != "stripe.png" || picks[0].Fallback != "" {
		t.Fatal("the author does not go first", picks)
	}
	a.Want = []string{"offer.png", "smile.png", "gone.png"}
	if got := p.Choose("", []artpack.Scene{a})[0]; got.Pose == "offer.png" || got.Expression != "ask.png" || strings.Count(got.Fallback, ";") != 2 {
		t.Fatal(got)
	}
	p.Files = slices.DeleteFunc(p.Files, func(f artpack.File) bool { return f.Role == "pose" && f.Name != "point.png" })
	a.Want = nil
	p.Files = append(p.Files, artpack.File{Name: "body_point.png", Role: "base"})
	if got := p.Choose("", []artpack.Scene{a, a, a}); got[0].Pose != "point.png" || got[1].Pose != "" || got[1].Fallback != "" || got[2].Pose != "point.png" {
		t.Fatal("the same gesture twice in a row", got)
	}
}

// A crash, a full disk or a broken file leaves the published edition as it was.
func TestInterruptedImport(t *testing.T) {
	p, files := testkit.Bolt(t, "../..")
	root := t.TempDir()
	if err := p.Save(root, files); err != nil {
		t.Fatal(err)
	}
	parent := filepath.Dir(artpack.Dir(root, p.Key()))
	stale, fresh := filepath.Join(parent, ".import-old"), filepath.Join(parent, ".import-new")
	for _, dir := range []string{stale, fresh} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "head.png"), []byte("half"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(stale, old, old); err != nil {
		t.Fatal(err)
	}
	next := p
	next.Revision++
	delete(files, "tie.png") // the copy stops half way
	if next.Save(root, files) == nil {
		t.Fatal("half a pack was published")
	}
	if _, err := os.Stat(artpack.Dir(root, next.Key())); !os.IsNotExist(err) {
		t.Fatal("half a pack is visible", err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatal("the leftover of a crash stays", err)
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Fatal("a running import was removed", err)
	}
	if err := p.Verify(root); err != nil {
		t.Fatal(err)
	}
	blocked := t.TempDir() // the place of the library is taken: the same answer as from a full disk
	if err := os.WriteFile(filepath.Join(blocked, "data"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if p.Save(blocked, files) == nil {
		t.Fatal("saved nowhere")
	}
}
