package pipeline

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/diskguard"
	"farms/internal/events"
	"farms/internal/llm"
	"farms/internal/orchestrator"
	"farms/internal/outbox"
	"farms/internal/recipes"
	"farms/internal/runner"
	"farms/internal/sanity"
	"farms/internal/telegram"
	"farms/internal/toolchain"
)

// PassOptions configures one locked pipeline pass. It is shared by `factory run` and the
// Visual Workbench UI so both execute exactly the same code path.
type PassOptions struct {
	Bot       *telegram.Bot
	Root      string
	Config    config.Config
	Store     *db.Store
	LockPath  string
	StageLock bool // scheduler has no manual factory.lock. All producers share stage_produce.lock.
	DryRun    bool
	Logger    *slog.Logger

	// A pass started by a person makes videos and folders for the posts of the plan. New posts are a separate decision.
	NoPlan  bool
	Brand   string          // only the work of this brand, empty: of every brand
	Sources map[string]bool // only these donor videos and what is made of them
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
	if !o.StageLock {
		lock, err := db.AcquireDaemonLock(o.LockPath)
		if err != nil {
			return fmt.Errorf("factory.lock зайнятий (інший run/ui вже працює): %w", err)
		}
		defer lock.Release()
	}
	if o.DryRun {
		lock, err := db.AcquireDaemonLock(db.StageLockPath(o.LockPath, db.StageProduce))
		if err != nil {
			return err
		}
		defer lock.Release()
	} else {
		lease, err := o.Store.AcquireStageLease(ctx, o.LockPath, db.StageProduce, 2*time.Minute)
		if err != nil {
			return fmt.Errorf("stage produce зайнятий: %w", err)
		}
		defer lease.Release()
	}
	if o.Bot == nil {
		o.Bot = telegram.FromConfig(o.Config)
	}
	if !o.DryRun && o.Bot != nil {
		defer o.Bot.Changes(ctx, o.Store, time.Now())
	}
	if !o.DryRun {
		if err := diskguard.EnsureLocked(ctx, o.Store, o.Root, o.Config); err != nil {
			o.Bot.Notify(ctx, "disk", "Disk Guard: запуск заблоковано. Перевірте диск.", "")
			return err
		}
	}

	bootID := fmt.Sprintf("run-%d-%d", os.Getpid(), time.Now().UnixNano())
	if !o.DryRun {
		if err := RecoverVoice(ctx, o.Store, o.Root); err != nil {
			return fmt.Errorf("озвучка після перерваного повернення версії: %w", err)
		}
		if err := o.Store.RecoverProduction(ctx, bootID, time.Now()); err != nil {
			return fmt.Errorf("відновлення перерваних задач: %w", err)
		}
	}
	eng, bus, err := BuildEngine(ctx, o.Root, o.Config, o.Store, o.Logger)
	if err != nil {
		return err
	}
	eng.noPlan, eng.brand, eng.sourceScope, eng.sourcesOnly = o.NoPlan, o.Brand, o.Sources, o.Sources != nil
	eng.alert = func(ctx context.Context, key, msg string) { o.Bot.Notify(ctx, key, msg, "") }
	eng.LLM.OnFallback = func(ctx context.Context, prompt string) { eng.alert(ctx, "llm", "LLM fallback · "+prompt) }
	eng.LLM.OnBudgetExceeded = func(ctx context.Context, msg string) {
		eng.alert(ctx, "budget", "LLM бюджет вичерпано · "+msg)
	}
	err = fn(eng, bootID)
	if o.DryRun {
		return err
	}
	_ = o.Store.CheckpointPassive(ctx)
	if err != nil {
		return err
	}
	if _, pErr := bus.PruneOldEvents(ctx, time.Now(), 0); pErr != nil && o.Logger != nil {
		o.Logger.Warn("помилка очищення старих подій", "err", pErr)
	}
	return nil
}

// Settle returns the work of a stopped job to its last finished part. The engine does the same before every job.
func Settle(ctx context.Context, o PassOptions) error {
	lease, err := o.Store.AcquireStageLease(ctx, o.LockPath, db.StageProduce, 2*time.Minute)
	if err != nil {
		return nil // somebody already works, and has recovered everything at the start
	}
	defer lease.Release()
	return o.Store.RecoverProduction(ctx, fmt.Sprintf("stop-%d-%d", os.Getpid(), time.Now().UnixNano()), time.Now())
}

// RecoverStartup returns work interrupted by a power loss or reboot to its last checkpoint before
// the first job starts. A busy factory.lock means that another process is alive and still working.
func RecoverStartup(ctx context.Context, o PassOptions) (db.StartupReport, error) {
	if o.DryRun {
		return db.StartupReport{}, nil
	}
	// The boot ID identifies a pass, not a dead owner. Only OS locks prove no stage is live.
	for _, path := range []string{o.LockPath, db.StageLockPath(o.LockPath, db.StageProduce),
		db.StageLockPath(o.LockPath, db.StagePublish), db.StageLockPath(o.LockPath, db.StageCollect)} {
		lock, err := db.AcquireDaemonLock(path)
		if errors.Is(err, db.ErrDaemonAlreadyRunning) {
			return db.StartupReport{}, nil
		}
		if err != nil {
			return db.StartupReport{}, err
		}
		defer lock.Release()
	}
	if err := o.Store.DropStageLeases(ctx); err != nil {
		return db.StartupReport{}, err
	}
	root := absRoot(o.Root)
	if err := RecoverVoice(ctx, o.Store, root); err != nil {
		return db.StartupReport{}, err
	}
	if err := outbox.Recover(ctx, o.Store, root); err != nil && o.Logger != nil {
		o.Logger.Warn("папки публікацій після перерваної роботи", "err", err)
	}
	// A copy of a version gets its name only when it is whole. An hour later nobody is writing an unnamed one.
	unnamed, _ := filepath.Glob(filepath.Join(root, "data", "revisions", "*", "new-*"))
	for _, dir := range unnamed {
		if st, err := os.Stat(dir); err == nil && time.Since(st.ModTime()) > time.Hour {
			_ = os.RemoveAll(dir)
		}
	}
	return recoverLocked(ctx, o, fmt.Sprintf("start-%d-%d", os.Getpid(), time.Now().UnixNano()),
		filepath.Join(root, "temp"), filepath.Join(root, "data", "cache"))
}

func recoverLocked(ctx context.Context, o PassOptions, bootID string, scanDirs ...string) (db.StartupReport, error) {
	r, err := o.Store.RecoverStartup(ctx, bootID, time.Now(), scanDirs...)
	if err == nil && r.Check > 0 {
		o.Bot.Notify(ctx, "publisher:recovery", fmt.Sprintf("ACTION_REQUIRED · перервані відправлення: %d. Перевірте результат у Studio.", r.Check), "")
	}
	return r, err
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
	client := llm.NewClient(cfg, cache, redactor).WithLedger(store).WithLogger(logger).WithGPULock(func(ctx context.Context) (func(), error) {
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

// checkSpace rechecks the volume between jobs of a long locked pass, before CAS.
func (e *Engine) checkSpace(ctx context.Context) error {
	if e.Config.DiskMinFreeGB == 0 {
		return nil
	}
	err := diskguard.EnsureLocked(ctx, e.Store, e.Root, e.Config)
	if err != nil && e.alert != nil {
		e.alert(ctx, "disk", "Disk Guard: чергу призупинено, перевірте диск.")
	}
	return err
}
