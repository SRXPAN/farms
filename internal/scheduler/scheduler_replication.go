package scheduler

import (
	"context"
	"path/filepath"
	"time"

	"farms/internal/events"
	"farms/internal/llm"
	"farms/internal/orchestrator"
	"farms/internal/replication"
	"farms/internal/sanity"
)

func (l *Loop) runReplication(ctx context.Context) error {
	if l.Options.Store == nil || l.Options.Root == "" {
		return nil
	}
	rules, err := l.Options.Store.ListReplicationRules(ctx)
	if err != nil {
		return err
	}
	hasEnabled := false
	for _, r := range rules {
		if r.Enabled {
			hasEnabled = true
			break
		}
	}
	if !hasEnabled {
		lanes, err := l.Options.Store.CloneLanesForMode(ctx, time.Now(), l.Options.Config.AllocatorMode)
		if err != nil || len(lanes) == 0 {
			return err
		}
	}

	redactor := events.NewRedactor(l.Options.Config.SecretValues()...)
	cache := llm.NewCache(filepath.Join(l.Options.Root, "data", "cache"))
	pools := orchestrator.NewPools(1, 2, 2)
	client := llm.NewClient(l.Options.Config, cache, redactor).
		WithLedger(l.Options.Store).
		WithLogger(l.Options.Logger).
		WithGPULock(func(ctx context.Context) (func(), error) {
			return pools.AcquireOrdered(ctx, orchestrator.GPULock())
		})
	gate, err := sanity.LoadDir(filepath.Join(l.Options.Root, "config"))
	if err != nil {
		return err
	}
	_, err = (&replication.Service{
		Root:          l.Options.Root,
		AllocatorMode: l.Options.Config.AllocatorMode,
		Store:         l.Options.Store,
		LLM:           client,
		Sanity:        gate,
	}).RunAuto(ctx, 2)
	return err
}
