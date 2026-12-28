package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"farms/internal/components"
	"farms/internal/config"
	"farms/internal/events"
	"farms/internal/server"
	"farms/internal/toolchain"
)

// runUI starts Workbench UI 2.0 on HTTP_ADDR (loopback only) and opens the browser.
func runUI(args []string, stdout, stderr io.Writer, logger *slog.Logger) int {
	fs := flag.NewFlagSet("ui", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", ".", "коренева директорія проєкту")
	envPath := fs.String("env", ".env", "шлях до .env")
	dbPath := fs.String("db", "data/factory.db", "шлях до factory.db")
	addr := fs.String("addr", "", "адреса UI (за замовчуванням HTTP_ADDR з .env або 127.0.0.1:8080)")
	program := fs.String("package", "", "тека встановленої програми: її файли версії оновлюють ферму перед запуском")
	noBrowser := fs.Bool("no-browser", false, "не відкривати браузер автоматично")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		return 2
	}
	// The desktop launcher passes a one-time stop token via the environment (never argv);
	// unset it at once so adapters and FFmpeg never inherit it.
	shutdownToken := strings.TrimSpace(os.Getenv("FACTORY_SHUTDOWN_TOKEN"))
	_ = os.Unsetenv("FACTORY_SHUTDOWN_TOKEN")

	if !wasFlagSet(fs, "root") {
		if exe, e := os.Executable(); e == nil {
			*root = uiRoot(".", exe)
		}
	}
	absRoot, err := filepath.Abs(*root)
	if err != nil {
		logger.Error("некоректний --root", "err", err)
		return 1
	}
	if *program != "" {
		if err := components.Sync(*program, absRoot, false); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
	}
	_ = toolchain.Resolve(absRoot).ActivateProcess()
	resolvedEnv := resolveDoctorEnvPath(absRoot, *envPath, wasFlagSet(fs, "env"))
	if !filepath.IsAbs(resolvedEnv) {
		resolvedEnv = filepath.Join(absRoot, resolvedEnv)
	}

	listen := strings.TrimSpace(*addr)
	var secrets []string
	if cfg, cErr := config.Load(resolvedEnv); cErr == nil {
		secrets = cfg.SecretValues()
		if listen == "" {
			listen = cfg.HTTPAddr
		}
	}
	if listen == "" {
		listen = "127.0.0.1:8080"
	}
	id := uiInstance(absRoot, resolvedEnv, *dbPath, wasFlagSet(fs, "db"))
	ln, existing, err := bindUI(listen, id, !wasFlagSet(fs, "addr"))
	if err != nil {
		logger.Error("UI не запущено", "err", err)
		return 1
	}
	if existing != "" {
		announceUI(stdout, stderr, existing, *noBrowser, true)
		return 0
	}
	defer ln.Close()
	owner, err := server.LockScheduler(absRoot)
	if err != nil {
		fmt.Fprintln(stderr, err)
		if other := findRunningUI(listen); other != "" {
			fmt.Fprintln(stderr, other)
		}
		return 1
	}
	defer owner.Release()
	if _, port, _ := net.SplitHostPort(listen); port != "0" && port != strconv.Itoa(ln.Addr().(*net.TCPAddr).Port) {
		fmt.Fprintf(stderr, "Порт %s зайнятий. Обрано %s.\n", port, ln.Addr())
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	store, lockPath, err := openMigratedStore(ctx, *root, *dbPath, wasFlagSet(fs, "db"))
	if err != nil {
		logger.Error("помилка відкриття БД", "err", err)
		return 1
	}
	defer func() { _ = store.Close() }()

	redactor := events.NewRedactor(secrets...)
	uiLog, closer, lErr := events.NewLogger(filepath.Join(absRoot, "logs", "factory.log"), redactor, stderr)
	if lErr != nil {
		uiLog = logger
	} else {
		defer func() { _ = closer.Close() }()
	}

	srv, err := server.New(server.Options{
		Owner: owner, Root: absRoot, EnvPath: resolvedEnv, Store: store, LockPath: lockPath, Logger: uiLog, Version: Version, Instance: id, Program: *program,
		ShutdownToken: shutdownToken,
	})
	if err != nil {
		logger.Error("не вдалося створити UI", "err", err)
		return 1
	}
	migration, err := store.LatestMigration(ctx)
	if err != nil {
		logger.Error("не вдалося прочитати міграцію БД", "err", err)
		return 1
	}
	err = srv.Serve(ctx, ln, func(url string) {
		announceUI(stdout, stderr, url, *noBrowser, false)
		fmt.Fprintf(stdout, "Збірка: %s · БД %s\n", buildLabel(Version, server.Build()), migration)
	})
	if err != nil {
		logger.Error("UI зупинено з помилкою", "err", err)
		return 1
	}
	return 0
}

func announceUI(stdout, stderr io.Writer, url string, noBrowser, existing bool) {
	hint := "залиште це вікно відкритим, Ctrl+C зупинить сервер"
	if existing {
		hint = "уже запущено"
	}
	fmt.Fprintf(stdout, "Visual Workbench: %s  (v%s · %s)\n", url, Version, hint)
	if !noBrowser {
		if err := openBrowser(url); err != nil {
			fmt.Fprintf(stderr, "Браузер не відкрився. Перейдіть за посиланням %s (%v)\n", url, err)
		}
	}
}
