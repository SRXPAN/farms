package update

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"farms/internal/backup"
	"farms/internal/components"
	"farms/internal/db"
)

// AfterUpdate tells the window that a switch started it, so it does not take the switch for an interrupted one.
const AfterUpdate = "--after-update"

// ErrBusy means that another process carries out the switch right now.
var ErrBusy = errors.New("оновлення вже триває")

// Switch carries out a prepared journal. It runs in a process of its own, from the core that worked until now.
type Switch struct {
	Root     string
	Wait     int           // the window that has to close before its file is replaced
	Patience time.Duration // how long a new version may take to answer
	Ports    [2]int        // where the window starts its core
	Say      func(string)

	j Journal
}

func (s *Switch) lock() (func(), error) {
	lock, err := db.AcquireDaemonLock(at(s.Root, "switch.lock"))
	if errors.Is(err, db.ErrDaemonAlreadyRunning) {
		return nil, ErrBusy
	}
	if err != nil {
		return nil, err
	}
	return func() { _ = lock.Release() }, nil
}

// InProgress reports whether a process carries out a switch of this farm.
func InProgress(root string) bool {
	free, err := (&Switch{Root: root}).lock()
	if err != nil {
		return errors.Is(err, ErrBusy)
	}
	free()
	return false
}

func (s *Switch) enter(p Phase) error {
	s.j.Phase = p
	err := s.j.write(s.Root)
	s.Say(string(p))
	return err
}

func (s *Switch) database() string { return filepath.Join(s.Root, "data", "factory.db") }

// Run switches to what the journal describes and returns an error when the old pair stays or comes back.
func (s *Switch) Run(ctx context.Context) error {
	free, err := s.lock()
	if err != nil {
		return err
	}
	defer free()
	if s.j = ReadJournal(s.Root); s.j.Phase != Ready {
		return errors.New("оновлення не підготовлено")
	}
	s.j.Started, s.j.Finished, s.j.Reason = time.Now().UTC(), time.Time{}, ""
	if err := s.enter(Backup); err != nil {
		return err
	}
	locks, err := s.ownFarm(ctx)
	if err != nil {
		return s.refuse(err)
	}
	if err := s.before(ctx); err != nil {
		locks()
		return s.refuse(err)
	}
	if err := s.enter(Close); err != nil {
		locks()
		return s.refuse(err)
	}
	if s.Wait != 0 {
		until := time.Now().Add(s.Patience)
		if !waitExit(s.Wait, func() bool { return time.Now().Before(until) }) {
			locks()
			return s.refuse(errors.New("вікно програми не закрилося"))
		}
	}
	onNextLogon(s.Root, true)
	if err = s.enter(Swap); err == nil {
		err = s.put()
	}
	locks()
	var w *window
	if err == nil {
		if err = s.enter(Verify); err == nil {
			w, err = s.prove(ctx)
		}
	}
	if err != nil {
		s.end(w)
		return s.takeBack(ctx, err)
	}
	s.j.Finished = time.Now().UTC()
	if err := s.enter(Done); err != nil {
		s.end(w)
		return s.takeBack(ctx, err)
	}
	onNextLogon(s.Root, false)
	_ = showVersion(s.j.Program, s.j.To)
	_ = os.RemoveAll(at(s.Root, "next"))
	if w != nil {
		w.free()
	}
	return nil
}

func (s *Switch) end(w *window) {
	if w != nil {
		w.end()
	}
}

// Resume ends a switch that a power cut has interrupted: always with the old pair, which is known to work.
func (s *Switch) Resume(ctx context.Context) error {
	free, err := s.lock()
	if err != nil {
		return err
	}
	defer free()
	s.j = ReadJournal(s.Root)
	cut := errors.New("оновлення перервалося, комп’ютер або програму було вимкнено")
	if !s.j.Phase.Active() {
		onNextLogon(s.Root, false)
		return nil
	}
	if s.Wait != 0 {
		until := time.Now().Add(s.Patience)
		waitExit(s.Wait, func() bool { return time.Now().Before(until) })
	}
	if !s.j.Phase.touched() {
		return s.refuse(cut)
	}
	if s.j.Reason != "" { // the first failure explains more than the second
		cut = errors.New(s.j.Reason)
	}
	return s.takeBack(ctx, cut)
}

// ownFarm waits until the old core has let the farm go.
func (s *Switch) ownFarm(ctx context.Context) (func(), error) {
	var held []*db.DaemonLock
	free := func() {
		for _, l := range held {
			_ = l.Release()
		}
	}
	until := time.Now().Add(s.Patience)
	for _, name := range []string{"scheduler.lock", "factory.lock"} {
		for {
			l, err := db.AcquireDaemonLock(filepath.Join(s.Root, "data", name))
			if err == nil {
				held = append(held, l)
				break
			}
			if !errors.Is(err, db.ErrDaemonAlreadyRunning) || time.Now().After(until) || ctx.Err() != nil {
				free()
				return nil, errors.New("ферма ще працює, зупинити її не вдалося")
			}
			time.Sleep(200 * time.Millisecond)
		}
	}
	return free, nil
}

// before does everything that can fail without touching the farm: the copy, the trial and the place for the way back.
func (s *Switch) before(ctx context.Context) error {
	store, err := db.Open(s.database())
	if err != nil {
		return err
	}
	name, err := backup.Create(ctx, store, s.Root, 1<<20) // the owner removes copies by the schedule, not this one
	if err = errors.Join(err, store.Close()); err != nil {
		return components.DiskError(fmt.Errorf("копію бази не зроблено: %w", err))
	}
	s.j.Backup = filepath.Base(name)
	previous := at(s.Root, "previous")
	if err := os.RemoveAll(previous); err != nil {
		return err
	}
	if err := copyFile(name, filepath.Join(previous, "factory.db")); err != nil {
		return err
	}
	if err := s.enter(Trial); err != nil {
		return err
	}
	if err := Rehearse(ctx, s.Root, at(s.Root, "next"), s.j.To, name, s.Patience); err != nil {
		return err
	}
	if err := s.enter(Save); err != nil {
		return err
	}
	if s.j.Kept, err = saveProgram(s.j.Program, filepath.Join(previous, "program")); err != nil {
		return err
	}
	if err := components.SaveVersion(s.Root, filepath.Join(previous, "farm")); err != nil {
		return err
	}
	return stage(at(s.Root, "next"), s.j.Program, s.j.Files)
}

// put replaces the files. Every file has been written next to its target, so only renames are left.
func (s *Switch) put() error {
	if err := swapIn(s.j.Program, s.j.Files); err != nil {
		return err
	}
	return dropExtra(s.j.Program, s.j.Kept, s.j.Files)
}

// prove starts the new pair the way a person does and reads the farm through it.
func (s *Switch) prove(ctx context.Context) (*window, error) {
	before, err := ReadFarm(ctx, at(s.Root, "previous", "factory.db"))
	if err != nil {
		return nil, err
	}
	var w *window
	var url string
	if s.j.Shell == "" {
		core, err := boot(ctx, s.Root, s.j.Program, s.Patience)
		if err != nil {
			return nil, err
		}
		defer core.stop()
		url = core.url
	} else {
		if w, err = openWindow(s.j.Shell, AfterUpdate); err != nil {
			return nil, fmt.Errorf("нова версія не запускається: %w", err)
		}
		if url, err = s.findCore(ctx, w); err != nil {
			return w, err
		}
	}
	if err := inspect(ctx, url, s.Root, s.j.To); err != nil {
		return w, err
	}
	after, err := ReadFarm(ctx, s.database())
	if err == nil {
		err = before.Lost(after)
	}
	return w, err
}

// lastWords is the last line the core of the window has written.
func lastWords(name string) string {
	raw, err := os.ReadFile(name)
	if err != nil {
		return "журнал порожній"
	}
	said := &tail{}
	_, _ = said.Write(raw)
	return said.last()
}

// findCore looks for the core of the window on the ports the window may choose.
func (s *Switch) findCore(ctx context.Context, w *window) (string, error) {
	for until := time.Now().Add(s.Patience); time.Now().Before(until) && ctx.Err() == nil; time.Sleep(300 * time.Millisecond) {
		if !w.alive() {
			return "", fmt.Errorf("нова версія зупинилася під час запуску: %s", lastWords(filepath.Join(s.Root, "logs", "desktop_backend.log")))
		}
		for port := s.Ports[0]; port <= s.Ports[1]; port++ {
			url := fmt.Sprintf("http://127.0.0.1:%d/", port)
			short, cancel := context.WithTimeout(ctx, time.Second)
			h, err := askHealth(short, url)
			cancel()
			if err == nil && h.OK && strings.EqualFold(filepath.Clean(h.Root), filepath.Clean(s.Root)) && h.Release == s.j.To {
				return url, nil
			}
		}
	}
	return "", errors.New("нова версія не відповіла вчасно")
}

// refuse ends a switch that has changed nothing.
func (s *Switch) refuse(why error) error {
	dropStaged(s.j.Program, s.j.Files)
	s.j.Reason, s.j.Finished = why.Error(), time.Now().UTC()
	err := s.enter(Refused)
	if s.j.Shell != "" && s.Wait != 0 && waitExit(s.Wait, func() bool { return false }) {
		s.reopen()
	}
	return errors.Join(why, err)
}

// takeBack returns the old program with the database it was made for. Every step may be repeated after a power cut.
func (s *Switch) takeBack(ctx context.Context, why error) error {
	s.j.Reason = why.Error()
	if err := s.enter(Rollback); err != nil {
		return errors.Join(why, err)
	}
	locks, err := s.ownFarm(ctx)
	if err == nil {
		err = s.restore()
		locks()
	}
	if err != nil { // the journal still says rollback: the next start goes on from here
		return errors.Join(why, fmt.Errorf("попередню версію ще не повернуто: %w", err))
	}
	s.j.Finished = time.Now().UTC()
	if err := s.enter(Returned); err != nil {
		return errors.Join(why, err)
	}
	onNextLogon(s.Root, false)
	if s.j.Shell != "" {
		s.reopen()
	}
	return why
}

func (s *Switch) restore() error {
	previous := at(s.Root, "previous")
	dropStaged(s.j.Program, s.j.Files)
	if err := stage(filepath.Join(previous, "program"), s.j.Program, s.j.Kept); err != nil {
		return err
	}
	if err := swapIn(s.j.Program, s.j.Kept); err != nil {
		return err
	}
	if err := dropExtra(s.j.Program, s.j.Files, s.j.Kept); err != nil {
		return err
	}
	if err := components.RestoreVersion(s.Root, filepath.Join(previous, "farm")); err != nil {
		return err
	}
	return replaceDB(filepath.Join(previous, "factory.db"), s.database())
}

func (s *Switch) reopen() {
	if w, err := openWindow(s.j.Shell, AfterUpdate); err == nil {
		w.free()
	} else {
		s.Say("вікно не відкрилося: " + err.Error())
	}
}
