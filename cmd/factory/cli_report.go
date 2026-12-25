package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
)

// runReport groups read-only acceptance reports of the OSS elements (TASKS.md, F2–F5).
func runReport(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		_, _ = fmt.Fprintln(stderr, "factory report ocr|dupes|vmaf|clones [--json]")
		return 2
	}
	fs := flag.NewFlagSet("report "+args[0], flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", ".", "коренева директорія")
	dbPath := fs.String("db", "data/factory.db", "шлях до factory.db")
	asJSON := fs.Bool("json", false, "вивести JSON")
	extra := reportFlags(args[0], fs)
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	ctx := context.Background()
	store, _, err := openMigratedStore(ctx, *root, *dbPath, wasFlagSet(fs, "db"))
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "помилка відкриття БД:", err)
		return 1
	}
	defer func() { _ = store.Close() }()
	result, text, err := buildReport(ctx, args[0], store, *root, extra, fs.Args())
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(result)
		return 0
	}
	_, _ = fmt.Fprint(stdout, text)
	return 0
}
