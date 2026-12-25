package runner

import (
	"context"
	"sync/atomic"
	"time"

	"farms/internal/models"
)

// exitGrace is how long a process may live after closing stdout before it is stopped.
const exitGrace = 15 * time.Second

// watch is the shared state of one execution: the last stdout activity, when stdout ended, and
// why the process was stopped (a timeout loses the job, a linger after the result does not).
type watch struct {
	activity atomic.Int64 // unix nanos of the last stdout line
	eof      atomic.Int64 // unix nanos when stdout closed, 0 while reading
	timedOut atomic.Bool
	lingered atomic.Bool
}

// runWatchdog stops the process tree on the total or idle limit, on cancellation, and when the
// process outlives its stdout by more than the grace period, so Wait never blocks forever.
func (r *Runner) runWatchdog(ctx context.Context, proc *managedProc, m models.AdapterManifest, w *watch, done <-chan struct{}) {
	started := time.Now()
	totalLimit := time.Duration(m.TimeoutSec) * time.Second
	idleLimit := time.Duration(m.IdleTimeoutSec) * time.Second
	grace := min(exitGrace, idleLimit)

	tickEvery := 250 * time.Millisecond
	if idleLimit < tickEvery {
		tickEvery = idleLimit / 2
	}
	ticker := time.NewTicker(tickEvery)
	defer ticker.Stop()

	for {
		select {
		case <-done:
			return
		case <-ctx.Done():
			w.timedOut.Store(true)
			_ = proc.KillTree()
			return
		case now := <-ticker.C:
			if eof := w.eof.Load(); eof != 0 {
				if now.Sub(time.Unix(0, eof)) >= grace {
					w.lingered.Store(true)
					_ = proc.KillTree()
					return
				}
				continue
			}
			last := time.Unix(0, w.activity.Load())
			if now.Sub(started) >= totalLimit || now.Sub(last) >= idleLimit {
				w.timedOut.Store(true)
				_ = proc.KillTree()
				return
			}
		}
	}
}
