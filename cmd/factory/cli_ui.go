package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"farms/internal/config"
	"farms/internal/events"
	"farms/internal/server"
	"farms/internal/toolchain"
)

// runUI starts the Phase 2.5 Visual Workbench on HTTP_ADDR (loopback only) and opens the browser.
func runUI(args []string, stdout, stderr io.Writer, logger *slog.Logger) int {
	fs := flag.NewFlagSet("ui", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", ".", "коренева директорія проєкту")
	envPath := fs.String("env", ".env", "шлях до .env")
	dbPath := fs.String("db", "data/factory.db", "шлях до factory.db")
	addr := fs.String("addr", "", "адреса UI (за замовчуванням HTTP_ADDR з .env або 127.0.0.1:8080)")
	noBrowser := fs.Bool("no-browser", false, "не відкривати браузер автоматично")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	absRoot, err := filepath.Abs(*root)
	if err != nil {
		logger.Error("некоректний --root", "err", err)
		return 1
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
	if err := server.ValidateLoopbackAddr(listen); err != nil {
		logger.Error("UI не запущено", "err", err)
		return 1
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
		Root: absRoot, EnvPath: resolvedEnv, Store: store, LockPath: lockPath, Logger: uiLog, Version: Version,
	})
	if err != nil {
		logger.Error("не вдалося створити UI", "err", err)
		return 1
	}
	err = srv.ListenAndServe(ctx, listen, func(url string) {
		_, _ = fmt.Fprintf(stdout, "Visual Workbench: %s  (Ctrl+C — зупинити)\n", url)
		if !*noBrowser {
			openBrowser(url)
		}
	})
	if err != nil {
		logger.Error("UI зупинено з помилкою", "err", err)
		return 1
	}
	return 0
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}
