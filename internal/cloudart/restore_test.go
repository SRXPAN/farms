package cloudart_test

import (
	"path/filepath"
	"testing"
	"time"

	"farms/internal/cloudart"
	"farms/internal/cloudart/testkit"
	"farms/internal/db"
	"farms/migrations"
)

func (f *farm) copy(name string) string {
	f.t.Helper()
	path := filepath.Join(f.root, name)
	if _, err := f.store.Writer().ExecContext(f.t.Context(), "VACUUM INTO ?", path); err != nil {
		f.t.Fatal(err)
	}
	return path
}

func (f *farm) restore(path string) db.Restored {
	f.t.Helper()
	held, err := f.store.RestoreFromSnapshot(f.t.Context(), path)
	if err != nil {
		f.t.Fatal(err)
	}
	if rows, err := f.store.Reader().Query("PRAGMA foreign_key_check"); err != nil || rows.Next() {
		f.t.Fatal("loose records", err)
	} else {
		_ = rows.Close()
	}
	return held
}

// lose replaces the disk: the same program with an empty base, only the copies are left.
func (f *farm) lose() {
	f.t.Helper()
	store, err := db.Open(filepath.Join(f.t.TempDir(), "factory.db"))
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() { store.Close() })
	if err := store.MigrateFS(f.t.Context(), migrations.FS); err != nil {
		f.t.Fatal(err)
	}
	f.store = store
}

// restarts works with a new program a few times and checks that nothing more has been ordered.
func (f *farm) restarts(want int) {
	f.t.Helper()
	for range 3 {
		f.run(f.engine(), 5)
		if got := f.fal.Taken(); got != want {
			f.t.Fatalf("provider accepted %d requests, want %d", got, want)
		}
	}
}

// Standard 03: the copy waits to send, the provider takes the request, the copy returns twice.
func TestRestoreKeepsTheAnswerOfTheProvider(t *testing.T) {
	f := start(t)
	f.agree("trial", 1, "trial")
	path := f.copy("before.db")
	f.run(f.engine(), 5)
	done := f.calls()[0]
	if f.fal.Taken() != 1 || done.State != cloudart.Made {
		t.Fatal("expected one completed trial before restore")
	}
	for range 2 {
		f.restore(path)
		f.restarts(1)
		if c, o := f.calls()[0], f.get(); len(f.calls()) != 1 || c.State != cloudart.Made || c.Provider != done.Provider || c.SHA != done.SHA || !c.Spent || c.Reserve != done.Reserve || o.State != cloudart.Pick {
			t.Fatalf("%+v\n%+v", c, o)
		}
	}
	// The owner may order more, and the limit counts the first drawing.
	f.agree("trial", 1, "trial")
	f.restarts(2)
	if o := f.get(); o.MaxCalls != 2 || len(o.Consents) != 2 {
		t.Fatalf("%+v", o)
	}
}

// Nothing of the present base is left. The request is found by its seed and paid for once.
func TestRestoreOnANewDiskLooksForTheRequest(t *testing.T) {
	f := start(t)
	f.agree("trial", 1, "trial")
	path := f.copy("before.db")
	f.later(2 * time.Hour)
	f.fal.Set(func(s *testkit.Fal) { s.Hold = true })
	if err := f.store.CloudAgree(t.Context(), f.get(), cloudart.Trial, cloudart.Consent{Stage: "trial", Calls: 1, Micro: 20_000, Minutes: 30}, nil, f.clock()); err != nil {
		t.Fatal(err)
	}
	f.run(f.engine(), 1)
	if f.fal.Taken() != 1 {
		t.Fatal("the request has to be at the provider")
	}
	f.lose()
	if held := f.restore(path); held.Drawings != 1 {
		t.Fatalf("%+v", held)
	}
	n, micro := cloudart.Used(f.calls())
	if f.count(cloudart.Unknown) != 1 || n != 1 || micro != 10_000 || f.get().Note == "" {
		t.Fatalf("%+v %+v", f.calls(), f.get())
	}
	// The provider does not answer for a long time: that is not a refusal.
	f.fal.Set(func(s *testkit.Fal) { s.Down = true })
	f.run(f.engine(), 2)
	f.later(3 * time.Hour)
	f.run(f.engine(), 2)
	if f.count(cloudart.Unknown) != 1 {
		t.Fatal("given up without an answer: ", f.calls())
	}
	f.fal.Set(func(s *testkit.Fal) { s.Down, s.Hold = false, false })
	f.run(f.engine(), 1)
	f.restore(path) // the same copy once more, in the middle of the search
	f.restarts(1)
	if f.count(cloudart.Made) != 1 || f.get().State != cloudart.Pick {
		t.Fatalf("%+v %+v", f.calls(), f.get())
	}
}

// The copy never got to send anything, but nobody can know that. It counts as spent and is not repeated.
func TestRestoreOfAnUnknownRequestIsNotSent(t *testing.T) {
	f := start(t)
	f.agree("trial", 2, many(2)...)
	path := f.copy("before.db")
	f.lose()
	f.restore(path)
	f.restarts(0)
	f.later(21 * time.Minute)
	f.restarts(0)
	if n, _ := cloudart.Used(f.calls()); f.count(cloudart.Lost) != 2 || n != 2 || f.get().State != cloudart.Pick {
		t.Fatalf("%+v %+v", f.calls(), f.get())
	}
	f.agree("trial", 1, "trial") // only a new consent of the owner sends
	f.restarts(1)
}

// The present base knows that a request has not been sent. The old consent does not pay for it after a restore.
func TestRestoreEndsTheOldConsent(t *testing.T) {
	f := start(t)
	f.agree("trial", 1, "trial")
	path := f.copy("before.db")
	if held := f.restore(path); held.Drawings != 1 {
		t.Fatalf("%+v", held)
	}
	f.restarts(0)
	if n, _ := cloudart.Used(f.calls()); n != 0 || f.count(cloudart.Canceled) != 1 {
		t.Fatalf("%+v", f.calls())
	}
}

// The program is closed while it sends, then the base comes back from a copy without a restart.
func TestRestoreWhileARequestHasNoAnswer(t *testing.T) {
	f := start(t)
	f.agree("trial", 1, "trial")
	before := f.copy("before.db")
	c := f.calls()[0]
	if err := f.store.CloudClaim(t.Context(), c, 10_000, f.clock()); err != nil {
		t.Fatal(err)
	}
	during := f.copy("during.db")
	cloud := cloudart.NewFal(func() (string, func(string) string) { return testkit.Key, f.fal.Address })
	if _, err := cloud.Send(t.Context(), c.Prompt, c.Seed, nil); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{before, during, before} {
		f.restore(path)
		f.restarts(1)
		if f.count(cloudart.Made) != 1 {
			t.Fatalf("%s: %+v", path, f.calls())
		}
	}
}

// A copy with a later answer than the present base brings that answer back.
func TestRestoreOfALaterCopy(t *testing.T) {
	f := start(t)
	f.agree("trial", 1, "trial")
	early := f.copy("early.db")
	f.run(f.engine(), 5)
	late := f.copy("late.db")
	f.lose()
	f.fal.Set(func(s *testkit.Fal) { s.Hidden = true })
	f.restore(early)
	f.run(f.engine(), 1)
	f.restore(late)
	f.restarts(1)
	if f.count(cloudart.Made) != 1 || f.get().State != cloudart.Pick {
		t.Fatalf("%+v %+v", f.calls(), f.get())
	}
}

// An order that is newer than the copy keeps its paid drawings, and a second brand is not touched.
func TestRestoreKeepsANewerOrder(t *testing.T) {
	f := start(t)
	path := f.copy("before.db")
	f.agree("trial", 1, "trial")
	f.run(f.engine(), 5)
	other := f.order
	other.ID = "art_000000000002"
	if err := f.store.CloudDraft(t.Context(), other, f.clock()); err != nil {
		t.Fatal(err)
	}
	f.restore(path)
	f.restarts(1)
	if o, err := f.store.CloudOrder(t.Context(), other.ID); err != nil || o.State != cloudart.Draft || o.Note != "" {
		t.Fatalf("%+v %v", o, err)
	}
	if n, _ := cloudart.Used(f.calls()); n != 1 || f.get().State != cloudart.Pick {
		t.Fatalf("%+v %+v", f.calls(), f.get())
	}
}

// The file of the base itself was put back by hand, so the copy is the newer one. What the copy has sent is looked for,
// not reported as unsent.
func TestRestoreOverAnOlderBase(t *testing.T) {
	f := start(t)
	f.agree("trial", 1, "trial")
	early := f.copy("early.db")
	f.fal.Set(func(s *testkit.Fal) { s.Lose = 1 })
	f.run(f.engine(), 1)
	late := f.copy("late.db")
	f.put(early)
	f.restore(late)
	f.restarts(1)
	if f.count(cloudart.Made) != 1 {
		t.Fatalf("%+v", f.calls())
	}
}

func (f *farm) put(path string) {
	f.t.Helper()
	if err := f.store.Close(); err != nil {
		f.t.Fatal(err)
	}
	s, err := db.Open(path)
	if err != nil {
		f.t.Fatal(err)
	}
	f.store = s
	f.t.Cleanup(func() { _ = s.Close() })
}
