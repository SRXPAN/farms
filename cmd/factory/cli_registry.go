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

	"farms/internal/db"
)

func runBrand(args []string, stdout, stderr io.Writer, logger *slog.Logger) int {
	if len(args) == 0 {
		_, _ = fmt.Fprintln(stderr, "Використання: factory brand <add|list|pause|resume> [прапорці]")
		return 2
	}
	switch args[0] {
	case "add":
		return runBrandAdd(args[1:], stdout, stderr, logger)
	case "list":
		return runBrandList(args[1:], stdout, stderr, logger)
	case "pause":
		return runBrandStatusChange("ACTIVE->PAUSED", "PAUSED", args[1:], stdout, stderr, logger)
	case "resume":
		return runBrandStatusChange("PAUSED->ACTIVE", "ACTIVE", args[1:], stdout, stderr, logger)
	default:
		logger.Error("невідома підкоманда brand", "subcommand", args[0])
		return 2
	}
}

func runBrandAdd(args []string, stdout, stderr io.Writer, logger *slog.Logger) int {
	fs := flag.NewFlagSet("brand add", flag.ContinueOnError)
	fs.SetOutput(stderr)

	root := fs.String("root", ".", "коренева директорія")
	dbPath := fs.String("db", "data/factory.db", "шлях до factory.db")
	id := fs.String("id", "", "ID бренду (необов'язково)")
	slug := fs.String("slug", "", "унікальний slug бренду")
	name := fs.String("name", "", "назва бренду")
	niche := fs.String("niche", "", "тематика/ніша")
	lang := fs.String("lang", "", "мова BCP-47 (напр. en-US)")
	country := fs.String("country", "", "код ринку (напр. US)")
	tz := fs.String("tz", "UTC", "таймзона IANA (напр. America/New_York)")
	voice := fs.String("voice", "", "voice_id")
	tmpl := fs.String("template", "default", "template_id")
	offerURL := fs.String("offer-url", "", "офер/редирект URL")
	utm := fs.String("utm", "", "utm_campaign")
	cta := fs.String("cta", "", "текст CTA")
	persona := fs.String("persona", "", "системний опис персони")
	autoApprove := fs.Bool("auto-approve", false, "пропускати REVIEW_BUFFER")

	if err := fs.Parse(args); err != nil {
		return 2
	}
	if err := db.CheckBrandName(*name); err != nil {
		logger.Error("не вдалося створити бренд", "err", err)
		return 2
	}
	ctx := context.Background()
	store, _, err := openMigratedStore(ctx, *root, *dbPath, wasFlagSet(fs, "db"))
	if err != nil {
		logger.Error("помилка відкриття БД", "err", err)
		return 1
	}
	defer func() { _ = store.Close() }()

	created, err := store.CreateBrand(ctx, db.Brand{
		ID:             *id,
		Slug:           *slug,
		Name:           *name,
		Niche:          *niche,
		Language:       *lang,
		MarketCountry:  *country,
		TargetTimezone: *tz,
		PersonaPrompt:  *persona,
		VoiceID:        *voice,
		TemplateID:     *tmpl,
		OfferURL:       *offerURL,
		UTMCampaign:    *utm,
		CTAText:        *cta,
		AutoApprove:    *autoApprove,
	}, time.Now())
	if err != nil {
		logger.Error("не вдалося створити бренд", "err", err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "Створено бренд %s (slug=%s, lang=%s, tz=%s)\n", created.ID, created.Slug, created.Language, created.TargetTimezone)
	return 0
}

func runBrandList(args []string, stdout, stderr io.Writer, logger *slog.Logger) int {
	fs := flag.NewFlagSet("brand list", flag.ContinueOnError)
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

	brands, err := store.ListBrands(ctx)
	if err != nil {
		logger.Error("помилка читання брендів", "err", err)
		return 1
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(brands)
		return 0
	}
	tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tSLUG\tНАЗВА\tМОВА\tТАЙМЗОНА\tСТАТУС")
	for _, b := range brands {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", b.ID, b.Slug, b.Name, b.Language, b.TargetTimezone, b.Status)
	}
	_ = tw.Flush()
	return 0
}

func runBrandStatusChange(_, targetStatus string, args []string, stdout, stderr io.Writer, logger *slog.Logger) int {
	fs := flag.NewFlagSet("brand status", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", ".", "коренева директорія")
	dbPath := fs.String("db", "data/factory.db", "шлях до factory.db")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		_, _ = fmt.Fprintln(stderr, "Очікується аргумент: <brand_id_or_slug>")
		return 2
	}
	ctx := context.Background()
	store, _, err := openMigratedStore(ctx, *root, *dbPath, wasFlagSet(fs, "db"))
	if err != nil {
		logger.Error("помилка відкриття БД", "err", err)
		return 1
	}
	defer func() { _ = store.Close() }()

	if err := store.SetBrandStatus(ctx, fs.Arg(0), targetStatus, time.Now()); err != nil {
		logger.Error("не вдалося змінити статус бренду", "err", err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "Бренд %s -> %s\n", fs.Arg(0), targetStatus)
	return 0
}

func runAccount(args []string, stdout, stderr io.Writer, logger *slog.Logger) int {
	if len(args) > 0 && args[0] == "login" {
		return browserCommand(true, args[1:], stdout, stderr)
	}
	if len(args) == 0 {
		_, _ = fmt.Fprintln(stderr, "Використання: factory account <add|list|pause|resume|ban> [прапорці]")
		return 2
	}
	switch args[0] {
	case "add":
		return runAccountAdd(args[1:], stdout, stderr, logger)
	case "list":
		return runAccountList(args[1:], stdout, stderr, logger)
	case "pause", "resume", "ban":
		return runAccountAction(args[0], args[1:], stdout, stderr, logger)
	default:
		logger.Error("невідома підкоманда account", "subcommand", args[0])
		return 2
	}
}

func runAccountAdd(args []string, stdout, stderr io.Writer, logger *slog.Logger) int {
	fs := flag.NewFlagSet("account add", flag.ContinueOnError)
	fs.SetOutput(stderr)

	root := fs.String("root", ".", "коренева директорія")
	dbPath := fs.String("db", "data/factory.db", "шлях до factory.db")
	id := fs.String("id", "", "ID акаунту (необов'язково)")
	brandID := fs.String("brand", "", "ID бренду")
	platform := fs.String("platform", "", "платформа (youtube|tiktok|instagram|facebook|threads|x)")
	handle := fs.String("handle", "", "нікнейм (@handle)")
	mode := fs.String("mode", "manual_outbox", "режим (manual_outbox|browser|android|official_api)")
	proxyID := fs.String("proxy", "", "ID проксі (опційно)")
	adbSerial := fs.String("adb", "", "ADB serial (опційно)")
	ctaMode := fs.String("cta-mode", "none", "режим CTA")
	maxPosts := fs.Int("max-posts", 2, "максимум постів на добу")
	winStart := fs.String("window-start", "09:00", "початок вікна HH:MM")
	winEnd := fs.String("window-end", "21:00", "кінець вікна HH:MM")
	status := fs.String("status", "", "початковий статус")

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

	acc := db.PlatformAccount{
		ID:                 *id,
		BrandID:            *brandID,
		Platform:           *platform,
		Handle:             *handle,
		ExecutionMode:      *mode,
		AccountStatus:      *status,
		MaxPostsPerDay:     *maxPosts,
		PostingWindowStart: *winStart,
		PostingWindowEnd:   *winEnd,
		CTAMode:            *ctaMode,
	}
	if *proxyID != "" {
		acc.ProxyID = proxyID
	}
	if *adbSerial != "" {
		acc.ADBSerial = adbSerial
	}

	created, err := store.RegisterAccount(ctx, acc, time.Now())
	if err != nil {
		logger.Error("не вдалося створити акаунт", "err", err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "Створено акаунт %s (brand=%s, platform=%s, handle=%s, status=%s)\n",
		created.ID, created.BrandID, created.Platform, created.Handle, created.AccountStatus)
	return 0
}

func runAccountList(args []string, stdout, stderr io.Writer, logger *slog.Logger) int {
	fs := flag.NewFlagSet("account list", flag.ContinueOnError)
	fs.SetOutput(stderr)

	root := fs.String("root", ".", "коренева директорія")
	dbPath := fs.String("db", "data/factory.db", "шлях до factory.db")
	brandID := fs.String("brand", "", "фільтр за brand_id")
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

	accounts, err := store.ListAccounts(ctx, *brandID)
	if err != nil {
		logger.Error("помилка читання акаунтів", "err", err)
		return 1
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(accounts)
		return 0
	}
	tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tБРЕНД\tПЛАТФОРМА\tHANDLE\tРЕЖИМ\tСТАТУС")
	for _, a := range accounts {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", a.ID, a.BrandID, a.Platform, a.Handle, a.ExecutionMode, a.AccountStatus)
	}
	_ = tw.Flush()
	return 0
}

func runAccountAction(action string, args []string, stdout, stderr io.Writer, logger *slog.Logger) int {
	fs := flag.NewFlagSet("account "+action, flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", ".", "коренева директорія")
	dbPath := fs.String("db", "data/factory.db", "шлях до factory.db")
	reason := fs.String("reason", "", "причина бану (лише для ban)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		_, _ = fmt.Fprintln(stderr, "Очікується аргумент: <account_id>")
		return 2
	}
	ctx := context.Background()
	store, _, err := openMigratedStore(ctx, *root, *dbPath, wasFlagSet(fs, "db"))
	if err != nil {
		logger.Error("помилка відкриття БД", "err", err)
		return 1
	}
	defer func() { _ = store.Close() }()

	if action == "ban" {
		// Same path as the Workbench (0025): the channel stops, its slots wait for the recovery form.
		res, bErr := store.MarkChannelBanned(ctx, fs.Arg(0), *reason, time.Now())
		if bErr != nil {
			logger.Error("не вдалося оновити акаунт", "err", bErr)
			return 1
		}
		_, _ = fmt.Fprintf(stdout, "Акаунт %s -> BANNED (на паузі публікацій: %d; заміна — «Змінити / Після бану» у студії каналу)\n", fs.Arg(0), res.Waiting)
		return 0
	}
	newStatus, rebound, err := store.SetAccountAction(ctx, fs.Arg(0), action, time.Now())
	if err != nil {
		logger.Error("не вдалося оновити акаунт", "err", err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "Акаунт %s -> %s (переприв'язано публікацій: %d)\n", fs.Arg(0), newStatus, rebound)
	return 0
}
