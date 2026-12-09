package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"text/tabwriter"
	"time"
)

func runSource(args []string, stdout, stderr io.Writer, logger *slog.Logger) int {
	if len(args) == 0 {
		_, _ = fmt.Fprintln(stderr, "Використання: factory source <add|list> [прапорці]")
		return 2
	}
	switch args[0] {
	case "add":
		return runSourceAdd(args[1:], stdout, stderr, logger)
	case "list":
		return runSourceList(args[1:], stdout, stderr, logger)
	default:
		logger.Error("невідома підкоманда source", "subcommand", args[0])
		return 2
	}
}

func runSourceAdd(args []string, stdout, stderr io.Writer, logger *slog.Logger) int {
	fs := flag.NewFlagSet("source add", flag.ContinueOnError)
	fs.SetOutput(stderr)

	root := fs.String("root", ".", "коренева директорія")
	dbPath := fs.String("db", "data/factory.db", "шлях до factory.db")
	asJSON := fs.Bool("json", false, "вивести JSON")

	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		_, _ = fmt.Fprintln(stderr, "Використання: factory source add [прапорці] <url>")
		return 2
	}

	ctx := context.Background()
	store, _, err := openMigratedStore(ctx, *root, *dbPath, wasFlagSet(fs, "db"))
	if err != nil {
		logger.Error("помилка відкриття БД", "err", err)
		return 1
	}
	defer func() { _ = store.Close() }()

	src, existed, err := store.AddOrGetSource(ctx, fs.Arg(0), time.Now())
	if err != nil {
		logger.Error("не вдалося додати джерело", "err", err)
		return 1
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string]any{"existed": existed, "source": src})
		return 0
	}

	if existed {
		_, _ = fmt.Fprintf(stdout, "Джерело вже зареєстровано: %s (статус=%s) — готове до Re-fanout для нових активних брендів\n", src.ID, src.Status)
		return 0
	}
	_, _ = fmt.Fprintf(stdout, "Додано джерело %s (platform=%s, external_id=%s, status=%s)\n", src.ID, src.OriginPlatform, src.ExternalID, src.Status)
	return 0
}

func runSourceList(args []string, stdout, stderr io.Writer, logger *slog.Logger) int {
	fs := flag.NewFlagSet("source list", flag.ContinueOnError)
	fs.SetOutput(stderr)

	root := fs.String("root", ".", "коренева директорія")
	dbPath := fs.String("db", "data/factory.db", "шлях до factory.db")
	asJSON := fs.Bool("json", false, "вивести JSON")

	if err := fs.Parse(args); err != nil {
		return 2
	}

	ctx := context.Background()
	store, _, err := openMigratedStore(ctx, *root, *dbPath, wasFlagSet(fs, "db"))
	if err != nil {
		logger.Error("помилка відкриття БД", "err", err)
		return 1
	}
	defer func() { _ = store.Close() }()

	sources, err := store.ListSources(ctx)
	if err != nil {
		logger.Error("помилка читання джерел", "err", err)
		return 1
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(sources)
		return 0
	}

	tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tПЛАТФОРМА\tEXTERNAL_ID\tТИП\tСТАТУС\tНАЗВА")
	for _, s := range sources {
		srcType := "—"
		if s.SourceType != nil && *s.SourceType != "" {
			srcType = *s.SourceType
		}
		title := s.Title
		if title == "" {
			title = "—"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", s.ID, s.OriginPlatform, s.ExternalID, srcType, s.Status, title)
	}
	_ = tw.Flush()
	return 0
}
