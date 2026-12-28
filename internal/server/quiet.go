package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"farms/internal/components"
	"farms/internal/db"
	"farms/internal/update"
)

// armedFor is how long a paused farm waits for the window to begin the switch.
var armedFor = 3 * time.Minute

var errPaused = errors.New("ферма на паузі перед оновленням. Скасуйте його або дочекайтеся кінця")

// quiet is the pause of the farm: new work is refused, the running one ends by itself, every lock is taken.
type quiet struct {
	mu     sync.Mutex
	on     bool
	armed  bool
	waits  string
	cancel context.CancelFunc
	ended  chan struct{}
}

// quietView tells the window what the pause waits for.
type quietView struct {
	On    bool   `json:"on"`
	Armed bool   `json:"armed"`
	Waits string `json:"waits,omitempty"`
}

func (q *quiet) view() quietView {
	q.mu.Lock()
	defer q.mu.Unlock()
	return quietView{q.on, q.armed, q.waits}
}

func (q *quiet) set(armed bool, waits string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.armed, q.waits = armed, waits
}

// workLocks name everything that writes into the farm. Other processes of the farm hold the same files.
func (s *Server) workLocks(withBackup bool) [][2]string {
	out := [][2]string{
		{s.opts.LockPath, "черговий прохід ферми"},
		{db.StageLockPath(s.opts.LockPath, db.StageProduce), "створення відео"},
		{db.StageLockPath(s.opts.LockPath, db.StagePublish), "публікація"},
		{db.StageLockPath(s.opts.LockPath, db.StageCollect), "збирання матеріалів"},
	}
	if withBackup {
		out = append(out, [2]string{filepath.Join(s.opts.Root, "data", "backup.lock"), "резервна копія"})
	}
	if s.setup != nil {
		out = append(out, [2]string{components.InstallLock(s.opts.Root), "встановлення компонентів"})
	}
	return out
}

// takeWork takes the locks that are free now. busy names the first work that still runs.
func (s *Server) takeWork(held map[string]func(), withBackup bool) (busy string, err error) {
	for _, l := range s.workLocks(withBackup) {
		if held[l[0]] != nil {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(l[0]), 0o755); err != nil {
			return "", err
		}
		lock, err := db.AcquireDaemonLock(l[0])
		if err == nil {
			held[l[0]] = func() { _ = lock.Release() }
		} else if !errors.Is(err, db.ErrDaemonAlreadyRunning) {
			return "", err
		} else if busy == "" {
			busy = l[1]
		}
	}
	if held["cloud"] == nil {
		if free, ok := s.cloud.TryHold(); ok {
			held["cloud"] = free
		} else if busy == "" {
			busy = "малювання в хмарі"
		}
	}
	if run := s.run.snapshot(); run.Running {
		busy = run.Kind
	}
	return busy, nil
}

func letGo(held map[string]func()) {
	for _, free := range held {
		free()
	}
}

// pause begins to calm the farm down. It ends armed, with a cancel or when nobody comes for it.
func (s *Server) pause() error {
	q := &s.quiet
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.on {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	q.on, q.armed, q.waits, q.cancel, q.ended = true, false, "", cancel, make(chan struct{})
	s.run.block(errPaused)
	go func(ended chan struct{}) {
		defer close(ended)
		held := map[string]func(){}
		err := s.calm(ctx, held)
		letGo(held)
		s.run.block(nil)
		q.mu.Lock()
		q.on, q.armed, q.waits = false, false, ""
		q.mu.Unlock()
		cancel()
		if err != nil {
			s.feed.add("warn", "Оновлення: "+err.Error())
		}
	}(q.ended)
	return nil
}

func (s *Server) calm(ctx context.Context, held map[string]func()) error {
	for {
		busy, err := s.takeWork(held, true)
		if err != nil {
			return fmt.Errorf("паузу не зроблено: %w", err)
		}
		if busy == "" {
			break
		}
		s.quiet.set(false, busy)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(300 * time.Millisecond):
		}
	}
	s.quiet.set(true, "")
	select {
	case <-ctx.Done():
		return nil
	case <-time.After(armedFor):
		return errors.New("вікно програми не почало оновлення, ферма працює далі")
	}
}

// unpause lets the farm work again and returns when it does.
func (s *Server) unpause() {
	q := &s.quiet
	q.mu.Lock()
	if !q.on {
		q.mu.Unlock()
		return
	}
	q.cancel()
	ended := q.ended
	q.mu.Unlock()
	<-ended
}

// calmNow is the short pause of a restore. A cleanup of a few seconds is waited for, longer work is named.
func (s *Server) calmNow(ctx context.Context) (func(), error) {
	if s.quiet.view().On {
		return nil, errPaused
	}
	s.run.block(errors.New("триває відновлення бази"))
	held := map[string]func(){}
	free := func() { letGo(held); s.run.block(nil) }
	busy, err := s.takeWork(held, false)
	for try := 0; err == nil && busy != "" && !s.run.isRunning() && try < 30 && ctx.Err() == nil; try++ {
		time.Sleep(300 * time.Millisecond)
		busy, err = s.takeWork(held, false)
	}
	if err == nil && busy != "" {
		err = fmt.Errorf("спершу дочекайтеся: %s", busy)
	}
	if err != nil {
		free()
		return nil, err
	}
	return free, nil
}

// block makes every new job of the window fail with why, nil allows them again.
func (rs *runState) block(why error) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.blocked = why
}

// heldBack answers for a version that still proves itself: it shows the farm and changes nothing.
func (s *Server) heldBack(w http.ResponseWriter, r *http.Request) bool {
	if !s.held.Load() || r.Method == http.MethodGet || r.Method == http.MethodHead || r.URL.Path == "/api/system/shutdown" {
		return false
	}
	w.Header().Set("Retry-After", "5")
	writeErr(w, http.StatusServiceUnavailable, errors.New("нова версія ще перевіряється, за мить усе запрацює"))
	return true
}

// startProven starts the work of the farm: at once, or when the switch has accepted this version. A switch that takes
// the version back ends this process instead.
func (s *Server) startProven(ctx context.Context) (stop func()) {
	if !s.held.Load() {
		defer s.finishUpdate()
		return s.startMaintenance(ctx)
	}
	ended := make(chan func(), 1)
	go func() {
		for update.Held(s.opts.Root) {
			select {
			case <-ctx.Done():
				ended <- func() {}
				return
			case <-time.After(500 * time.Millisecond):
			}
			update.Adopt(s.opts.Root)
		}
		ended <- s.startMaintenance(ctx)
		s.held.Store(false)
		s.finishUpdate()
	}()
	return func() { (<-ended)() }
}
