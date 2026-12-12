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
	"farms/internal/pipeline"
	"farms/internal/publisher"
)

type Loop struct {
	Options  pipeline.PassOptions
	Settings config.Growth
	Warn     func(string)
	mu       sync.Mutex
	enabled  bool
	cancel   context.CancelFunc
	wake     chan struct{}
}

func New(o pipeline.PassOptions, g config.Growth, warn func(string)) *Loop {
	return &Loop{Options: o, Settings: g, enabled: g.Enabled, wake: make(chan struct{}, 1), Warn: warn}
}

func (l *Loop) Set(enabled bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.enabled == enabled {
		return
	}
	l.enabled = enabled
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

func (l *Loop) Run(ctx context.Context) {
	for ctx.Err() == nil {
		l.mu.Lock()
		tick, cancel := context.WithCancel(ctx)
		l.cancel = cancel
		enabled := l.enabled
		l.mu.Unlock()
		if enabled {
			l.cycle(tick)
		}
		cancel()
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
	c := analytics.Collector{Root: o.Root, Lock: o.LockPath, Store: o.Store, Config: o.Config, Bot: o.Bot}
	svc := publisher.Service{Root: o.Root, LockPath: o.LockPath, Store: o.Store, Config: o.Config, Bot: o.Bot}
	// Run reach checks before the next submission. Skip publishing when health cannot be read.
	_, err := c.Collect(ctx)
	if err != nil {
		l.report(ctx, "metrics", err)
	}
	if ctx.Err() != nil || errors.Is(err, db.ErrDaemonAlreadyRunning) {
		return
	}
	if err == nil || errors.Is(err, analytics.ErrIncomplete) {
		_, err = svc.Run(ctx, publisher.Options{})
		l.report(ctx, "publish", err)
	}
	if ctx.Err() != nil {
		return
	}
	l.report(ctx, "topics", pipeline.RunAutoTopics(ctx, o))
	if ctx.Err() != nil {
		return
	}
	l.report(ctx, "channels", c.Poll(ctx))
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
