package main

import (
	"context"
	"encoding/json"
	"errors"
	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/diskguard"
	"farms/internal/telegram"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"farms/internal/models"
	"farms/internal/outbox"
	"farms/internal/pipeline"
)

func runOutbox(args []string, stdout, stderr io.Writer, logger *slog.Logger) int {
	fs := flag.NewFlagSet("outbox", flag.ContinueOnError)
	fs.SetOutput(stderr)

	root := fs.String("root", ".", "коренева директорія")
	dbPath := fs.String("db", "data/factory.db", "шлях до factory.db")
	status := fs.String("status", "", "фільтр за статусом (SCHEDULED|EXPORTED|PUBLISHED)")
	doExport := fs.Bool("export", true, "експортувати заплановані manual_outbox пакети")
	dryRun := fs.Bool("dry-run", false, "перевірити без запису файлів і змін у БД")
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

	exitCode := 0
	var refresh db.Refresh
	if *doExport && (*status == "" || *status == string(models.PubScheduled)) {
		if !*dryRun {
			cfg, err := config.Load(filepath.Join(*root, ".env"))
			if err != nil && !errors.Is(err, config.ErrEnvMissing) {
				fmt.Fprintln(stderr, err)
				return 1
			}
			lock, err := db.AcquireDaemonLock(lockPath)
			if err != nil {
				fmt.Fprintln(stderr, err)
				return 1
			}
			defer lock.Release()
			bot := telegram.FromConfig(cfg)
			if err = diskguard.EnsureLocked(ctx, store, *root, cfg); err != nil {
				bot.Notify(ctx, "disk", "Disk Guard: запуск заблоковано", "")
				fmt.Fprintln(stderr, err)
				return 1
			}
			defer bot.Changes(ctx, store, time.Now())
			refresh = pipeline.EvidenceRefresh(pipeline.PassOptions{Root: *root, Config: cfg, Store: store, Logger: logger})
		}
		// Broken packages are isolated: logged, moved to FAILED and the rest is still exported.
		res, err := outbox.ExportDueFor(ctx, store, *root, *dryRun, func() time.Time { return time.Now().UTC() }, logger, nil, refresh)
		if err != nil {
			logger.Error("помилка читання черги outbox", "err", err)
			return 1
		}
		if res.Failed > 0 {
			_, _ = fmt.Fprintf(stderr, "Експортовано: %d, пропущено з помилкою (FAILED): %d\n", res.Exported, res.Failed)
			for _, e := range res.Errors {
				_, _ = fmt.Fprintf(stderr, "  - %s\n", e)
			}
			exitCode = 1
		}
	}

	pubs, err := store.ListOutboxPublications(ctx, *status)
	if err != nil {
		logger.Error("помилка списку outbox", "err", err)
		return 1
	}

	type outRow struct {
		ID       string `json:"id"`
		Date     string `json:"date"`
		Account  string `json:"account_id"`
		Platform string `json:"platform"`
		Status   string `json:"status"`
		Dir      string `json:"dir"`
	}
	rows := make([]outRow, 0, len(pubs))
	for _, p := range pubs {
		pkgDir, dateStr, _, _ := outbox.PackageDir(*root, p)
		rows = append(rows, outRow{ID: p.ID, Date: dateStr, Account: p.AccountID, Platform: p.Platform, Status: p.Status, Dir: pkgDir})
	}

	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(rows)
		return exitCode
	}

	tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "PUB_ID\tДАТА\tАКАУНТ\tПЛАТФОРМА\tСТАТУС\tПАПКА")
	for _, r := range rows {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", r.ID, r.Date, r.Account, r.Platform, r.Status, r.Dir)
	}
	_ = tw.Flush()
	return exitCode
}

func runPublish(args []string, stdout, stderr io.Writer, logger *slog.Logger) int {
	if len(args) > 0 && args[0] != "confirm" {
		return browserCommand(false, args, stdout, stderr)
	}
	if len(args) == 0 || args[0] != "confirm" {
		_, _ = fmt.Fprintln(stderr, "Використання: factory publish confirm <publication_id> --url <post_url> [--visibility public|unlisted|private]")
		return 2
	}
	fs := flag.NewFlagSet("publish confirm", flag.ContinueOnError)
	fs.SetOutput(stderr)

	root := fs.String("root", ".", "коренева директорія")
	dbPath := fs.String("db", "data/factory.db", "шлях до factory.db")
	visibility := fs.String("visibility", "", "фактична видимість (public, unlisted, private), без неї пост не потрапить у публічні KPI")
	postURL := fs.String("url", "", "публічне посилання на опубліковане відео")

	reordered := reorderFlagsBeforePositional(args[1:], map[string]bool{"root": true, "db": true, "url": true, "visibility": true})
	if err := fs.Parse(reordered); err != nil {
		return 2
	}
	if fs.NArg() != 1 || strings.TrimSpace(*postURL) == "" {
		_, _ = fmt.Fprintln(stderr, "Використання: factory publish confirm <publication_id> --url <post_url> [--visibility public|unlisted|private]")
		return 2
	}

	ctx := context.Background()
	store, _, err := openMigratedStore(ctx, *root, *dbPath, wasFlagSet(fs, "db"))
	if err != nil {
		logger.Error("помилка відкриття БД", "err", err)
		return 1
	}
	defer func() { _ = store.Close() }()

	pubID := fs.Arg(0)
	if err := store.ConfirmExport(ctx, pubID, *postURL, *visibility, time.Now()); err != nil {
		logger.Error("помилка підтвердження публікації", "pub_id", pubID, "err", err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "Підтверджено публікацію %s -> PUBLISHED\n", pubID)
	return 0
}

func runApprove(args []string, stdout, stderr io.Writer, logger *slog.Logger) int {
	fs := flag.NewFlagSet("approve", flag.ContinueOnError)
	force := fs.Bool("force", false, "явно схвалити навіть QC FAILED")
	seen := fs.Int64("check", 0, "номер перевірки, результат якої ви бачили")
	fs.SetOutput(stderr)

	root := fs.String("root", ".", "коренева директорія")
	dbPath := fs.String("db", "data/factory.db", "шлях до factory.db")
	reordered := reorderFlagsBeforePositional(args, map[string]bool{"root": true, "db": true, "check": true})
	if err := fs.Parse(reordered); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		_, _ = fmt.Fprintln(stderr, "Використання: factory approve [прапорці] <variant_id>")
		return 2
	}

	ctx := context.Background()
	store, _, err := openMigratedStore(ctx, *root, *dbPath, wasFlagSet(fs, "db"))
	if err != nil {
		logger.Error("помилка відкриття БД", "err", err)
		return 1
	}
	defer func() { _ = store.Close() }()

	varID := fs.Arg(0)
	decision, err := store.VideoDecision(ctx, varID)
	if err != nil {
		logger.Error("помилка читання перевірки", "variant_id", varID, "err", err)
		return 1
	}
	if decision != nil && *seen == 0 {
		_, _ = fmt.Fprintf(stderr, "Остання перевірка цього файла має номер %d, оцінка %d зі 100. Перегляньте відео й повторіть команду з --check %d\n", decision.ID, decision.Score, decision.ID)
		return 1
	}
	if err := store.ApproveReviewed(ctx, varID, time.Now(), *force, *seen); err != nil {
		logger.Error("помилка схвалення варіанта", "variant_id", varID, "err", err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "Варіант %s схвалено -> READY\n", varID)
	return 0
}

func reorderFlagsBeforePositional(args []string, valueFlags map[string]bool) []string {
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "-") && a != "-" {
			flags = append(flags, a)
			name := strings.TrimLeft(a, "-")
			if eq := strings.IndexByte(name, '='); eq >= 0 {
				continue
			}
			if valueFlags[name] && i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
			continue
		}
		pos = append(pos, a)
	}
	return append(flags, pos...)
}
