// Command factory is the Fast-Core Frankenstein Content Factory CLI entrypoint.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	_ "time/tzdata"

	"farms/internal/db"
	"farms/internal/doctor"
	"farms/internal/mapgen"
	"farms/internal/toolchain"
	"farms/internal/update"
	"farms/migrations"
)

// Version identifies the current build of the factory CLI.
const Version = "1.0.0-rc6"

func main() {
	_ = toolchain.Resolve(".").ActivateProcess()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, logger))
}

func run(args []string, stdout, stderr io.Writer, logger *slog.Logger) int {
	if len(args) == 0 {
		printUsage(stdout)
		return 0
	}

	switch args[0] {
	case "daemon", "metrics", "channel", "shield", "topic", "reply", "meta":
		return growthCLI(args, stdout, stderr)
	case "replication":
		return replicationCLI(args[1:], stdout, stderr)
	case "report":
		return runReport(args[1:], stdout, stderr)
	case "media":
		return runMedia(args[1:], stdout, stderr)
	case "backup", "cleanup":
		return maintenance(args[0], args[1:], stdout, stderr)
	case "doctor":
		return runDoctor(args[1:], stdout, stderr, logger)
	case "map":
		return runMap(args[1:], stdout, stderr, logger)
	case "brand":
		return runBrand(args[1:], stdout, stderr, logger)
	case "account":
		return runAccount(args[1:], stdout, stderr, logger)
	case "source":
		return runSource(args[1:], stdout, stderr, logger)
	case "outbox":
		return runOutbox(args[1:], stdout, stderr, logger)
	case "devices":
		return runDevices(args[1:], stdout, stderr, logger)
	case "publish":
		return runPublish(args[1:], stdout, stderr, logger)
	case "approve":
		return runApprove(args[1:], stdout, stderr, logger)
	case "run":
		return runPipelineCommand(args[1:], stdout, stderr, logger)
	case "status":
		return runStatus(args[1:], stdout, stderr, logger)
	case "retry":
		return runRetry(args[1:], stdout, stderr, logger)
	case "setup":
		return runSetup(args[1:], stdout, stderr)
	case "secrets":
		return runSecrets(args[1:], stdout, stderr)
	case "ui":
		return runUI(args[1:], stdout, stderr, logger)
	case "update":
		return runUpdate(args[1:], stdout, stderr)
	case "version", "--version", "-v":
		_, _ = fmt.Fprintf(stdout, "%s\n", Version)
		return 0
	case "help", "-h", "--help":
		printUsage(stdout)
		return 0
	default:
		logger.Error("невідома команда", "command", args[0])
		printUsage(stderr)
		return 2
	}
}

func runDoctor(args []string, stdout, stderr io.Writer, logger *slog.Logger) int {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.SetOutput(stderr)

	root := fs.String("root", ".", "коренева директорія проєкту")
	envPath := fs.String("env", ".env", "шлях до файлу .env")
	asJSON := fs.Bool("json", false, "вивести результат у форматі JSON")

	if err := fs.Parse(args); err != nil {
		return 2
	}

	_ = toolchain.Resolve(*root).ActivateProcess()
	resolvedEnv := resolveDoctorEnvPath(*root, *envPath, wasFlagSet(fs, "env"))
	checks := doctor.Run(context.Background(), doctor.DefaultDepsForRoot(*root), *root, resolvedEnv)

	var err error
	if *asJSON {
		err = doctor.WriteJSON(stdout, checks)
	} else {
		err = doctor.WriteTable(stdout, checks)
	}
	if err != nil {
		logger.Error("помилка виводу звіту doctor", "err", err)
		return 1
	}

	if doctor.HasFailures(checks) {
		return 1
	}
	return 0
}

func runMap(args []string, stdout, stderr io.Writer, logger *slog.Logger) int {
	fs := flag.NewFlagSet("map", flag.ContinueOnError)
	fs.SetOutput(stderr)

	root := fs.String("root", ".", "коренева директорія проєкту")
	file := fs.String("file", "PROJECT_MAP.md", "шлях до карти проєкту")
	checkOnly := fs.Bool("check", false, "перевірити актуальність карти без перезапису")

	if err := fs.Parse(args); err != nil {
		return 2
	}

	mapPath := *file
	if !filepath.IsAbs(mapPath) && *root != "." {
		mapPath = filepath.Join(*root, mapPath)
	}

	generated, err := mapgen.Generate(*root)
	if err != nil {
		logger.Error("помилка генерації карти проєкту", "err", err)
		return 1
	}

	changed, err := mapgen.Sync(mapPath, generated, *checkOnly)
	if err != nil {
		logger.Error("помилка синхронізації PROJECT_MAP.md", "err", err)
		return 1
	}

	if *checkOnly {
		if changed {
			_, _ = fmt.Fprintf(stderr, "PROJECT_MAP.md застарів — виконай `factory map`\n")
			return 1
		}
		_, _ = fmt.Fprintf(stdout, "PROJECT_MAP.md актуальний\n")
		return 0
	}

	if changed {
		_, _ = fmt.Fprintf(stdout, "PROJECT_MAP.md оновлено\n")
	} else {
		_, _ = fmt.Fprintf(stdout, "PROJECT_MAP.md вже актуальний\n")
	}
	return 0
}

func openMigratedStore(ctx context.Context, root, dbFlag string, dbExplicit bool) (*db.Store, string, error) {
	dbPath := dbFlag
	if !dbExplicit && root != "." {
		dbPath = filepath.Join(root, "data", "factory.db")
	}
	store, err := db.Open(dbPath)
	if err != nil {
		return nil, "", err
	}
	if err := update.Migrate(ctx, store, root, migrations.FS); err != nil {
		_ = store.Close()
		return nil, "", err
	}
	lockPath := filepath.Join(root, "data", "factory.lock")
	return store, lockPath, nil
}

func wasFlagSet(fs *flag.FlagSet, name string) bool {
	set := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == name {
			set = true
		}
	})
	return set
}

func resolveDoctorEnvPath(root, envFlag string, envExplicit bool) string {
	if !envExplicit && root != "." {
		return filepath.Join(root, ".env")
	}
	return envFlag
}

func printUsage(w io.Writer) {
	_, _ = fmt.Fprintf(w, `Fast-Core Frankenstein Factory (%s)

Використання:
  factory <команда> [прапорці]

Доступні команди:
  backup    Онлайн-копія SQLite у backups/
  cleanup   Очистити прострочені файли [--dry-run]
  doctor    Перевірити середовище, бінарники, .env, GPU/LLM та диск
            Прапорці: --root . --env .env --json
  map       Оновити або перевірити авто-секцію PROJECT_MAP.md
            Прапорці: --root . --file PROJECT_MAP.md --check
  brand     Керування брендами: add | list | pause | resume
  account   Керування акаунтами платформ: add | list | pause | resume | ban
  source    Керування донорами: add <url> | list
  outbox    Експорт/список ручних публікацій (manual_outbox)
  daemon    Фоновий цикл без HTTP
  channel add --brand ID --url URL [--interval 60] | channel list
  topic auto [--posts 1] [--shots 8] ID on|off
  metrics collect | metrics clicks PUBLICATION_ID TOTAL
  shield status [ID] | shield reset ID
  replication list | set --from BRAND --to BRAND [--min24 N] [--min48 N] [--off] | delete RULE_ID
  reply "comment"    Локальна чернетка
  meta create|status|publish instagram|threads [CONTAINER_ID]
  account login <account_id>
  devices   scan | list | dump <serial> | screen <serial> | provision | warmup
  publish --due [--dry-run] [--account ID] [--visibility MODE]
  publish   Підтвердження публікації: publish confirm <publication_id> --url <post_url> [--visibility public|unlisted|private]
  approve   Схвалення варіанта в REVIEW_BUFFER: approve <variant_id> [--force]
  run       Запустити одноразовий конвеєр обробки (--dry-run)
  status    Показати стан демона, лічильники статусів та проблемні задачі (--json)
  retry     Повторити збійну задачу: retry [--force-reupload] <source|clip|variant|publication> <id>
  setup     Перевірити ПК, встановити або полагодити компоненти встановленої ферми
            Прапорці: --root . --package ТЕКА --install base,voice-uk --repair ID --verify --accept-licenses --json
  secrets   Ключі сервісів: status | find --dir ТЕКА | protect | unprotect | service-on | service-off | start-over
  ui        Workbench 2.0 у браузері (HTTP_ADDR, стандартно 127.0.0.1:8080)
            Прапорці: --root . --env .env --addr <host:port> --no-browser
  update    Замінити встановлену версію підготовленою: switch | resume --root ТЕКА [--wait PID] (запускає вікно програми)
  version   Показати версію програми
  help      Показати цю довідку

Заплановані команди:
  serve     Оркестратор-демон і Telegram-бот (Фаза 3+)
`, Version)
}
