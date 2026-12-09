package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/events"
	"farms/internal/llm"
	"farms/internal/orchestrator"
	"farms/internal/pipeline"
	"farms/internal/recipes"
	"farms/internal/runner"
	"farms/internal/sanity"
	"farms/internal/toolchain"
)

func runPipelineCommand(args []string, stdout, stderr io.Writer, logger *slog.Logger) int {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(stderr)

	root := fs.String("root", ".", "коренева директорія")
	envPath := fs.String("env", ".env", "шлях до .env")
	dbPath := fs.String("db", "data/factory.db", "шлях до factory.db")
	dryRun := fs.Bool("dry-run", false, "перевірка конвеєра без реальних змін")
	asJSON := fs.Bool("json", false, "вивести JSON")

	if err := fs.Parse(args); err != nil {
		return 2
	}

	resolvedEnv := resolveDoctorEnvPath(*root, *envPath, wasFlagSet(fs, "env"))
	cfg, err := config.Load(resolvedEnv)
	if err != nil {
		logger.Error("не вдалося завантажити .env", "err", err)
		return 1
	}
	if errs := cfg.Validate(); len(errs) > 0 && !*dryRun {
		logger.Error("невалідна конфігурація", "err", errs[0])
		return 1
	}

	layout := toolchain.Resolve(*root)
	_ = layout.ActivateProcess()

	ctx := context.Background()
	store, lockPath, err := openMigratedStore(ctx, *root, *dbPath, wasFlagSet(fs, "db"))
	if err != nil {
		logger.Error("помилка відкриття БД", "err", err)
		return 1
	}
	defer func() { _ = store.Close() }()

	lock, err := db.AcquireDaemonLock(lockPath)
	if err != nil {
		logger.Error("не вдалося захопити factory.lock", "err", err)
		return 1
	}
	defer func() { _ = lock.Release() }()

	bootID := fmt.Sprintf("run-%d-%d", os.Getpid(), time.Now().UnixNano())
	if _, rErr := store.RecoverStuckJobs(ctx, bootID, time.Now(), 30*time.Minute, filepath.Join(*root, "temp"), filepath.Join(*root, "data", "cache")); rErr != nil {
		logger.Error("помилка RecoverStuckJobs", "err", rErr)
		return 1
	}

	redactor := events.NewRedactor(cfg.SecretValues()...)
	runLog, logCloser, lErr := events.NewLogger(filepath.Join(*root, "logs", "factory.log"), redactor, stderr)
	if lErr != nil {
		runLog = logger
	} else {
		defer func() { _ = logCloser.Close() }()
	}

	cat, err := recipes.LoadDir(filepath.Join(*root, "config", "recipes"))
	if err != nil {
		runLog.Error("помилка завантаження рецептів", "err", err)
		return 1
	}
	gate, err := sanity.LoadDir(filepath.Join(*root, "config"))
	if err != nil {
		runLog.Error("помилка завантаження Sanity Gate", "err", err)
		return 1
	}

	hw, _ := toolchain.DetectHardware(ctx, cfg.HardwareDevice, toolchain.ProbeDeps{
		LookPath: func(f string) (string, error) { p, _, e := layout.LookPath(f); return p, e },
	})
	cache := llm.NewCache(filepath.Join(*root, "data", "cache"))
	bus := events.NewBus(store, redactor)
	pools := orchestrator.NewPools(1, 2, 2)
	eng := &pipeline.Engine{
		Root:     *root,
		Config:   cfg,
		Store:    store,
		Runner:   runner.New(pools, bus, redactor, runLog).WithToolchain(layout),
		LLM:      llm.NewClient(cfg, cache, redactor),
		Cache:    cache,
		Sanity:   gate,
		Recipes:  cat,
		Layout:   layout,
		Hardware: hw,
		Logger:   runLog,
	}

	sum, err := eng.RunOnce(ctx, bootID, *dryRun)
	_ = store.CheckpointPassive(ctx)
	if err != nil {
		runLog.Error("збій виконання конвеєра", "err", err)
		return 1
	}
	if _, pErr := bus.PruneOldEvents(ctx, time.Now(), 0); pErr != nil {
		runLog.Warn("помилка очищення старих подій", "err", pErr)
	}

	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(sum)
		return 0
	}
	_, _ = fmt.Fprintf(stdout, "Конвеєр завершено (dry_run=%v): sources=%d, clips=%d, rendered=%d, exported=%d\n",
		sum.DryRun, sum.SourcesProcessed, sum.ClipsReady, sum.VariantsRendered, sum.PublicationsExported)
	return 0
}
