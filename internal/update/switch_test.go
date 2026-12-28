package update

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/components"
	"farms/internal/db"
)

func TestUpdateAndTheWayBack(t *testing.T) {
	b := newBench(t)
	put(t, filepath.Join(b.root, "config", "shared.txt"), []byte("changed by the buyer"))
	before, err := ReadFarm(t.Context(), b.database())
	if err != nil {
		t.Fatal(err)
	}
	b.ready("0.3.0", "")
	if err := b.switcher().Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	j := ReadJournal(b.root)
	if j.Phase != Done || j.Backup == "" || j.Finished.IsZero() {
		t.Fatalf("%+v", j)
	}
	if pack, err := components.InstalledPack(b.root); err != nil || pack.Version != "0.3.0" {
		t.Fatal(pack.Version, err)
	}
	for _, dir := range []string{b.program, b.root} {
		if string(read(t, filepath.Join(dir, "config", "shared.txt"))) != "shared 0.3.0" {
			t.Error("the version file is old in", dir)
		}
		if _, err := os.Stat(filepath.Join(dir, "config", "only-0.2.0.txt")); !os.IsNotExist(err) {
			t.Error("a file of the old version stays in", dir)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(b.program, "*"+staged)); len(left) > 0 {
		t.Error(left)
	}
	if _, err := os.Stat(filepath.Join(b.root, "backups", j.Backup)); err != nil {
		t.Error(err)
	}
	after, err := ReadFarm(t.Context(), b.database())
	if err != nil || after.Migration <= before.Migration {
		t.Fatal("the database is not migrated", after.Migration, err)
	}
	if err := before.Lost(after); err != nil {
		t.Fatal(err)
	}

	// Work of the new version stays when the buyer returns to the old one.
	store := b.open()
	if _, err := store.CreateBrand(t.Context(), db.Brand{ID: "br_new", Slug: "n", Name: "N", Niche: "x", Language: "uk-UA", MarketCountry: "UA", Status: "ACTIVE"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	m := b.manager(store)
	if m.Previous() != "0.2.0" {
		t.Fatal("no way back:", m.Previous())
	}
	if err := m.Back(); err != nil {
		t.Fatal(err)
	}
	m.Wait()
	if st, _ := m.Status(); st.Error != "" {
		t.Fatal(st.Error)
	}
	_ = store.Close()
	if err := b.switcher().Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if string(read(t, filepath.Join(b.program, ShellExe))) != "window 0.2.0" {
		t.Error("the old window is not back")
	}
	if farm, err := ReadFarm(t.Context(), b.database()); err != nil || len(farm.Rows["brands"]) != 2 {
		t.Fatal("work after the update is lost", err)
	}
	if ReadJournal(b.root).Kind != KindBack {
		t.Error("the story does not name the return")
	}
}

// Every failure of a version on the real farm returns the old program together with its database.
func TestAFailedVersionIsTakenBack(t *testing.T) {
	for how, want := range map[string]string{
		"live-nostart":      "бракує бібліотеки",
		"live-badmigration": "nowhere",
		"live-silent":       "не відповіла вчасно",
		"live-nopages":      "не відкриває",
		"live-loses":        "публікації",
	} {
		t.Run(how, func(t *testing.T) {
			b := newBench(t)
			put(t, filepath.Join(b.root, "config", "shared.txt"), []byte("changed by the buyer"))
			was := b.state()
			b.ready("0.3.0", how)
			err := b.switcher().Run(t.Context())
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatal(err)
			}
			if j := ReadJournal(b.root); j.Phase != Returned || !strings.Contains(j.Reason, want) {
				t.Fatalf("%+v", j)
			}
			b.same(was)
			core, err := boot(t.Context(), b.root, b.program, 15*time.Second) // the old pair works
			if err != nil {
				t.Fatal(err)
			}
			defer core.stop()
			if err := inspect(t.Context(), core.url, b.root, "0.2.0"); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// The power may go off after any step. The next start finds the farm as it was.
func TestAPowerCutReturnsTheOldPair(t *testing.T) {
	for phase, want := range map[Phase]Phase{Backup: Refused, Trial: Refused, Save: Refused, Close: Refused, Swap: Returned, Verify: Returned, "half": Returned, Rollback: Returned} {
		t.Run(string(phase), func(t *testing.T) {
			b := newBench(t)
			was := b.state()
			how, at := "", phase
			if phase == Rollback {
				how = "live-nostart"
			}
			if phase == "half" {
				at = Swap
			}
			b.ready("0.3.0", how)
			exe, _ := os.Executable()
			out, _ := exec.Command(exe, "cut", b.root, string(at)).CombinedOutput()
			if j := ReadJournal(b.root); j.Phase != at {
				t.Fatalf("%s: %s", j.Phase, out)
			}
			if phase == "half" { // some files are new, some still wait
				if err := swapIn(b.program, ReadJournal(b.root).Files[:3]); err != nil {
					t.Fatal(err)
				}
			}
			if err := b.switcher().Resume(t.Context()); err == nil {
				t.Fatal("an interrupted switch is not a success")
			}
			if j := ReadJournal(b.root); j.Phase != want || j.Reason == "" {
				t.Fatalf("%+v", j)
			}
			b.same(was)
			if err := b.switcher().Resume(t.Context()); err != nil { // the second start has nothing to do
				t.Fatal(err)
			}
		})
	}
}

func TestAFarmAtWorkIsNotSwitched(t *testing.T) {
	b := newBench(t)
	was := b.state()
	b.ready("0.3.0", "")
	lock, err := db.AcquireDaemonLock(filepath.Join(b.root, "data", "factory.lock"))
	if err != nil {
		t.Fatal(err)
	}
	s := b.switcher()
	s.Patience = time.Second
	if err := s.Run(t.Context()); err == nil || ReadJournal(b.root).Phase != Refused {
		t.Fatal(err)
	}
	_ = lock.Release()
	b.same(was)
}

// A place that cannot be written shows before the first file is replaced.
func TestALockedFolderChangesNothing(t *testing.T) {
	b := newBench(t)
	was := b.state()
	b.ready("0.3.0", "")
	busy := filepath.Join(b.program, "config", "shared.txt"+staged)
	put(t, filepath.Join(busy, "x"), nil)
	if err := b.switcher().Run(t.Context()); err == nil || ReadJournal(b.root).Phase != Refused {
		t.Fatal(err)
	}
	_ = os.RemoveAll(busy)
	b.same(was)
}
