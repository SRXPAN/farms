// Package scheduler runs one bounded sequence at a time for the UI or headless daemon.
package scheduler

import (
	"context"
	"errors"
	"sync"
	"time"

	"farms/internal/analytics"
	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/devices"
	"farms/internal/feeds"
	"farms/internal/healthchecks"
	"farms/internal/pipeline"
	"farms/internal/publisher"
)

type Loop struct {
	Options      pipeline.PassOptions
	Settings     config.Growth
	Healthchecks *healthchecks.Client
	Warn         func(string)
	// Reload returns the present settings and why they cannot be used. Every cycle starts with it, so a key saved or
	// removed in the window needs no restart. Without it the loop keeps the settings of its start.
	Reload          func() (config.Config, error)
	waiting         string // the reason already reported
	mu              sync.Mutex
	enabled         bool
	online, running bool
	next            time.Time
	cancel          context.CancelFunc
	wake            chan struct{}
	stuckSeen       map[string]bool // overdue slots already reported (scheduler_stuck.go)
	stuckAt         time.Time
}

func New(o pipeline.PassOptions, g config.Growth, warn func(string)) *Loop {
	return &Loop{
		Options:      o,
		Settings:     g,
		Healthchecks: healthchecks.FromConfig(o.Config),
		Warn:         warn,
		enabled:      g.Enabled,
		wake:         make(chan struct{}, 1),
	}
}

func (l *Loop) Set(enabled bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.enabled == enabled {
		return
	}
	l.enabled = enabled
	l.next = time.Time{}
	if !enabled && l.cancel != nil {
		l.cancel()
	}
	if enabled {
		select {
		case l.wake <- struct{}{}:
		default:
		}
	}
}

type Status struct {
	Online  bool   `json:"online"`
	Enabled bool   `json:"enabled"`
	Running bool   `json:"running"`
	Next    string `json:"next_tick"`
}

func (l *Loop) Status() Status {
	if l == nil {
		return Status{}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	s := Status{Online: l.online, Enabled: l.online && l.enabled, Running: l.running}
	if s.Enabled && !l.next.IsZero() {
		s.Next = db.FormatTime(l.next)
	}
	return s
}

// Tick only advances an armed timer. It cannot enable a paused or unowned worker.
func (l *Loop) Tick() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.online || !l.enabled || l.running || l.next.IsZero() {
		return false
	}
	l.next = time.Time{}
	select {
	case l.wake <- struct{}{}:
	default:
	}
	return true
}

// refresh reports whether a cycle may start. A broken configuration never runs with the keys of the last good one.
func (l *Loop) refresh() bool {
	if l.Reload == nil {
		return true
	}
	cfg, err := l.Reload()
	l.Options.Config, l.Healthchecks = cfg, healthchecks.FromConfig(cfg)
	reason := ""
	if err != nil {
		reason = err.Error()
	}
	if reason != l.waiting && reason != "" && l.Warn != nil {
		l.Warn("Автопілот чекає на налаштування: " + reason)
	}
	l.waiting = reason
	return err == nil
}

func (l *Loop) Run(ctx context.Context) {
	l.mu.Lock()
	l.online = true
	l.mu.Unlock()
	defer func() { l.mu.Lock(); l.online = false; l.running = false; l.mu.Unlock() }()
	for ctx.Err() == nil {
		l.mu.Lock()
		tick, cancel := context.WithCancel(ctx)
		l.cancel = cancel
		enabled := l.enabled
		l.running = enabled
		l.next = time.Time{}
		// A timer and a manual wake can arrive together. Consume both once.
		select {
		case <-l.wake:
		default:
		}
		l.mu.Unlock()
		if ready := l.refresh(); ready && enabled {
			l.cycle(tick)
		} else if err := l.runCampaigns(tick, time.Now()); err != nil && l.Warn != nil {
			// Campaign deadlines pass while the autopilot is off as well.
			l.Warn("Кампанії клієнтів · не вдалося перевірити кінцеву дату")
		}
		cancel()
		if ctx.Err() == nil && l.Healthchecks != nil {
			if err := l.Healthchecks.PingCycle(ctx); err != nil && l.Warn != nil {
				l.Warn("Healthchecks · " + err.Error())
			}
		}
		l.mu.Lock()
		l.running = false
		l.cancel = nil
		if l.enabled && len(l.wake) == 0 {
			l.next = time.Now().Add(l.Settings.Tick)
		}
		l.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-l.wake:
		case <-time.After(l.Settings.Tick):
		}
	}
}

func (l *Loop) cycle(ctx context.Context) {
	o := l.Options
	if o.Store == nil {
		return
	}
	o.StageLock = true
	phones := &devices.Service{Root: o.Root, Store: o.Store, Config: o.Config}
	l.report(ctx, "warmup", runWarmup(ctx, o.Store, time.Now, phones.Warmup))
	l.report(ctx, "campaigns", l.runCampaigns(ctx, time.Now()))
	if ctx.Err() != nil {
		return
	}
	c := analytics.Collector{Root: o.Root, Lock: o.LockPath, Store: o.Store, Config: o.Config, Bot: o.Bot}
	svc := publisher.Service{Root: o.Root, LockPath: o.LockPath, Store: o.Store, Config: o.Config, Bot: o.Bot, Refresh: pipeline.EvidenceRefresh(o)}
	// Run reach checks before the next submission. Skip publishing when health cannot be read.
	_, err := c.Collect(ctx)
	if err != nil {
		l.report(ctx, "metrics", err)
	}
	if ctx.Err() != nil {
		return
	}
	l.report(ctx, "allocator", l.runAllocator(ctx))
	if ctx.Err() != nil {
		return
	}
	if err == nil || errors.Is(err, analytics.ErrIncomplete) || errors.Is(err, db.ErrDaemonAlreadyRunning) {
		_, pErr := svc.Run(ctx, publisher.Options{})
		l.report(ctx, "publish", pErr)
	}
	l.report(ctx, "stuck", l.checkStuck(ctx, time.Now()))
	if ctx.Err() != nil {
		return
	}
	l.report(ctx, "topics", pipeline.RunAutoTopics(ctx, o))
	if ctx.Err() != nil {
		return
	}
	l.report(ctx, "channels", c.Poll(ctx))
	if ctx.Err() == nil {
		if rep, fErr := (&feeds.Poller{Extract: pipeline.ArticleExtractor(o.Root, o.Config, o.Store, o.Logger)}).PollAll(ctx, o.Store, false, true); fErr != nil {
			l.report(ctx, "feeds", fErr)
		} else if len(rep.Errors) > 0 && l.Warn != nil {
			l.Warn("Feeds · часткові помилки: " + rep.Errors[0])
		}
	}
	if ctx.Err() == nil {
		l.report(ctx, "replication", l.runReplication(ctx))
	}
}
func (l *Loop) report(ctx context.Context, stage string, err error) {
	if err == nil || ctx.Err() != nil || errors.Is(err, db.ErrDaemonAlreadyRunning) {
		return
	}
	msg := "Autopilot · " + stage + " · перевірте стан задач"
	if l.Warn != nil {
		l.Warn(msg)
	}
	l.Options.Bot.Notify(ctx, "autopilot:"+stage, msg, "")
}
