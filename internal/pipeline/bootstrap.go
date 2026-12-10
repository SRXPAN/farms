package pipeline

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/events"
	"farms/internal/llm"
	"farms/internal/orchestrator"
	"farms/internal/recipes"
	"farms/internal/runner"
	"farms/internal/sanity"
	"farms/internal/toolchain"
)

// PassOptions configures one locked pipeline pass. It is shared by `factory run` and the
// Visual Workbench UI so both execute exactly the same code path.
type PassOptions struct {
	Root     string
	Config   config.Config
	Store    *db.Store
	LockPath string
	DryRun   bool
	Logger   *slog.Logger
}

// RunPass takes the single-instance daemon lock, recovers stuck jobs, runs one pass and prunes
// old pipeline events. The lock is released when the pass ends, so CLI and UI never overlap.
func RunPass(ctx context.Context, o PassOptions) (RunSummary, error) {
	sum := RunSummary{DryRun: o.DryRun}
	err := withLockedEngine(ctx, o, func(eng *Engine, bootID string) error {
		var rErr error
		sum, rErr = eng.RunOnce(ctx, bootID, o.DryRun)
		return rErr
	})
	return sum, err
}

// withLockedEngine runs fn under data/factory.lock with crash recovery done first, then
// checkpoints the WAL and prunes old events. Pipeline passes and topic jobs (Scout, Generate)
// share it, so they can never process jobs concurrently with each other or with `factory run`.
func withLockedEngine(ctx context.Context, o PassOptions, fn func(eng *Engine, bootID string) error) error {
	o.Root = absRoot(o.Root)
	lock, err := db.AcquireDaemonLock(o.LockPath)
	if err != nil {
		return fmt.Errorf("factory.lock зайнятий (інший run/ui вже працює): %w", err)
	}
	defer func() { _ = lock.Release() }()

	bootID := fmt.Sprintf("run-%d-%d", os.Getpid(), time.Now().UnixNano())
	if _, rErr := o.Store.RecoverStuckJobs(ctx, bootID, time.Now(), 30*time.Minute,
		filepath.Join(o.Root, "temp"), filepath.Join(o.Root, "data", "cache")); rErr != nil {
		return fmt.Errorf("RecoverStuckJobs: %w", rErr)
	}
	eng, bus, err := BuildEngine(ctx, o.Root, o.Config, o.Store, o.Logger)
	if err != nil {
		return err
	}
	err = fn(eng, bootID)
	_ = o.Store.CheckpointPassive(ctx)
	if err != nil {
		return err
	}
	if _, pErr := bus.PruneOldEvents(ctx, time.Now(), 0); pErr != nil && o.Logger != nil {
		o.Logger.Warn("помилка очищення старих подій", "err", pErr)
	}
	return nil
}

// absRoot makes the project root absolute. Adapters run with cwd = their own folder, so every
// path the core sends them (workdir, audio_path, output_path, project_root) must be absolute;
// with the CLI default --root "." they used to resolve inside adapters/<stage>/<name>/.
func absRoot(root string) string {
	if abs, err := filepath.Abs(root); err == nil {
		return abs
	}
	return root
}

// BuildEngine assembles an Engine: recipes, Sanity Gate, hardware probe, runner with the
// bundled toolchain, and an LLM client that holds GPU_LOCK only for local models.
func BuildEngine(ctx context.Context, root string, cfg config.Config, store *db.Store, logger *slog.Logger) (*Engine, *events.Bus, error) {
	root = absRoot(root)
	layout := toolchain.Resolve(root)
	_ = layout.ActivateProcess()

	cat, err := recipes.LoadDir(filepath.Join(root, "config", "recipes"))
	if err != nil {
		return nil, nil, fmt.Errorf("завантаження рецептів: %w", err)
	}
	gate, err := sanity.LoadDir(filepath.Join(root, "config"))
	if err != nil {
		return nil, nil, fmt.Errorf("завантаження Sanity Gate: %w", err)
	}
	hw, _ := toolchain.DetectHardware(ctx, cfg.HardwareDevice, toolchain.ProbeDeps{
		LookPath: func(f string) (string, error) { p, _, e := layout.LookPath(f); return p, e },
	})

	redactor := events.NewRedactor(cfg.SecretValues()...)
	cache := llm.NewCache(filepath.Join(root, "data", "cache"))
	bus := events.NewBus(store, redactor)
	pools := orchestrator.NewPools(1, 2, 2)
	client := llm.NewClient(cfg, cache, redactor).WithLogger(logger).WithGPULock(func(ctx context.Context) (func(), error) {
		return pools.AcquireOrdered(ctx, orchestrator.GPULock())
	})
	return &Engine{
		Root:     root,
		Config:   cfg,
		Store:    store,
		Runner:   runner.New(pools, bus, redactor, logger).WithToolchain(layout),
		LLM:      client,
		Cache:    cache,
		Sanity:   gate,
		Recipes:  cat,
		Layout:   layout,
		Hardware: hw,
		Logger:   logger,
	}, bus, nil
}
