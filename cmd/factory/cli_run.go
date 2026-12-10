package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"

	"farms/internal/config"
	"farms/internal/events"
	"farms/internal/pipeline"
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

	ctx := context.Background()
	store, lockPath, err := openMigratedStore(ctx, *root, *dbPath, wasFlagSet(fs, "db"))
	if err != nil {
		logger.Error("помилка відкриття БД", "err", err)
		return 1
	}
	defer func() { _ = store.Close() }()

	redactor := events.NewRedactor(cfg.SecretValues()...)
	runLog, logCloser, lErr := events.NewLogger(filepath.Join(*root, "logs", "factory.log"), redactor, stderr)
	if lErr != nil {
		runLog = logger
	} else {
		defer func() { _ = logCloser.Close() }()
	}

	sum, err := pipeline.RunPass(ctx, pipeline.PassOptions{
		Root: *root, Config: cfg, Store: store, LockPath: lockPath, DryRun: *dryRun, Logger: runLog,
	})
	if err != nil {
		runLog.Error("збій виконання конвеєра", "err", err)
		return 1
	}

	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(sum)
		return 0
	}
	_, _ = fmt.Fprintf(stdout, "Конвеєр завершено (dry_run=%v): sources=%d, clips=%d, rendered=%d, exported=%d, failed_exports=%d\n",
		sum.DryRun, sum.SourcesProcessed, sum.ClipsReady, sum.VariantsRendered, sum.PublicationsExported, sum.PublicationsFailed)
	for _, w := range sum.Warnings {
		_, _ = fmt.Fprintf(stdout, "  ! %s\n", w)
	}
	return 0
}
