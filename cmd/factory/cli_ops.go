package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"sort"
	"strings"
	"text/tabwriter"
	"time"
)

func runStatus(args []string, stdout, stderr io.Writer, logger *slog.Logger) int {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.SetOutput(stderr)

	root := fs.String("root", ".", "коренева директорія")
	dbPath := fs.String("db", "data/factory.db", "шлях до factory.db")
	asJSON := fs.Bool("json", false, "вивести JSON")

	if err := fs.Parse(args); err != nil {
		return 2
	}

	ctx := context.Background()
	store, lockPath, err := openMigratedStore(ctx, *root, *dbPath, wasFlagSet(fs, "db"))
	if err != nil {
		logger.Error("помилка відкриття БД", "err", err)
		return 1
	}
	defer func() { _ = store.Close() }()

	rep, err := store.GetStatusReport(ctx, lockPath)
	if err != nil {
		logger.Error("помилка отримання статусу", "err", err)
		return 1
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(rep)
		return 0
	}

	daemonState := "ЗУПИНЕНО"
	if rep.DaemonRunning {
		daemonState = "ПРАЦЮЄ (lock активний)"
	}
	_, _ = fmt.Fprintf(stdout, "Демон: %s\n\n", daemonState)

	tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ТАБЛИЦЯ\tСТАТУСИ")
	for _, table := range []string{"brands", "platform_accounts", "sources", "source_clips", "variants", "publications"} {
		counts := rep.Counts[table]
		if len(counts) == 0 {
			_, _ = fmt.Fprintf(tw, "%s\t—\n", table)
			continue
		}
		keys := make([]string, 0, len(counts))
		for k := range counts {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			parts = append(parts, fmt.Sprintf("%s=%d", k, counts[k]))
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\n", table, strings.Join(parts, ", "))
	}
	_ = tw.Flush()

	if len(rep.Problems) > 0 {
		_, _ = fmt.Fprintln(stdout, "\nПроблемні задачі (NEEDS_HUMAN / QUARANTINE / FAILED):")
		ptw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(ptw, "СУТНІСТЬ\tID\tСТАТУС\tКОД\tПРИЧИНА")
		for _, p := range rep.Problems {
			_, _ = fmt.Fprintf(ptw, "%s\t%s\t%s\t%s\t%s\n", p.Entity, p.ID, p.Status, p.ErrorCode, p.ErrorReason)
		}
		_ = ptw.Flush()
	}
	return 0
}

func runRetry(args []string, stdout, stderr io.Writer, logger *slog.Logger) int {
	fs := flag.NewFlagSet("retry", flag.ContinueOnError)
	fs.SetOutput(stderr)

	root := fs.String("root", ".", "коренева директорія")
	dbPath := fs.String("db", "data/factory.db", "шлях до factory.db")
	forceReupload := fs.Bool("force-reupload", false, "дозволити повторне завантаження публікації після commit_point_reached=1")

	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 2 {
		_, _ = fmt.Fprintln(stderr, "Використання: factory retry [--force-reupload] <source|clip|variant|publication> <id>")
		return 2
	}

	ctx := context.Background()
	store, _, err := openMigratedStore(ctx, *root, *dbPath, wasFlagSet(fs, "db"))
	if err != nil {
		logger.Error("помилка відкриття БД", "err", err)
		return 1
	}
	defer func() { _ = store.Close() }()

	entity, id := fs.Arg(0), fs.Arg(1)
	nextStatus, err := store.ManualRetry(ctx, entity, id, *forceReupload, time.Now())
	if err != nil {
		logger.Error("помилка retry", "entity", entity, "id", id, "err", err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "Задачу %s/%s повернуто в %s\n", entity, id, nextStatus)
	return 0
}
