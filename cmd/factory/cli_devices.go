package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"text/tabwriter"

	"farms/internal/config"
	"farms/internal/devices"
	"farms/internal/toolchain"
)

func runDevices(args []string, stdout, stderr io.Writer, logger *slog.Logger) int {
	if len(args) == 0 {
		_, _ = fmt.Fprintln(stderr, "Використання: factory devices <scan|list|dump|screen|provision|warmup> [аргументи]")
		return 2
	}
	switch args[0] {
	case "scan":
		return runDevicesScan(args[1:], stdout, stderr, logger)
	case "list":
		return runDevicesList(args[1:], stdout, stderr, logger)
	case "dump":
		return runDevicesDump(args[1:], stdout, stderr, logger)
	case "screen":
		return runDevicesScreen(args[1:], stdout, stderr, logger)
	case "provision", "warmup":
		return runDeviceSetup(args[0], args[1:], stdout, stderr)
	default:
		_, _ = fmt.Fprintf(stderr, "Невідома підкоманда devices: %s\n", args[0])
		return 2
	}
}

func runDeviceSetup(command string, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("devices "+command, flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", ".", "коренева директорія")
	envPath := fs.String("env", ".env", "шлях до .env")
	id := fs.String("id", "", "ID пристрою")
	var region, key string
	if command == "provision" {
		fs.StringVar(&region, "region", "", "активний регіон, наприклад US")
		fs.StringVar(&key, "proxy-key", "", "назва ключа в .env, наприклад PROXY_US_1")
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *id == "" || fs.NArg() != 0 || (command == "provision" && (region == "" || key == "")) {
		fs.Usage()
		return 2
	}
	ctx := context.Background()
	svc, closeFn, err := loadDevicesService(ctx, *root, *envPath, wasFlagSet(fs, "env"))
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "Не вдалося відкрити БД.")
		return 1
	}
	defer closeFn()
	if command == "provision" {
		err = svc.Provision(ctx, *id, region, key, nil)
	} else {
		err = svc.Warmup(ctx, *id)
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	state, err := svc.Store.Onboarding(ctx, *id)
	if err != nil || json.NewEncoder(stdout).Encode(state) != nil {
		return 1
	}
	if command == "provision" {
		_, _ = fmt.Fprintln(stderr, "Для ручного входу й наступних перевірок залиште шлюз Workbench запущеним.")
	}
	return 0
}

func loadDevicesService(ctx context.Context, root, envPath string, envSet bool) (devices.Service, func(), error) {
	resolvedEnv := resolveDoctorEnvPath(root, envPath, envSet)
	cfg, err := config.Load(resolvedEnv)
	if err != nil {
		cfg = config.Config{}
	}
	_ = toolchain.Resolve(root).ActivateProcess()
	store, _, err := openMigratedStore(ctx, root, "data/factory.db", false)
	if err != nil {
		return devices.Service{}, nil, err
	}
	svc := devices.Service{Root: root, Store: store, Config: cfg}
	return svc, func() { _ = store.Close() }, nil
}

func runDevicesScan(args []string, stdout, stderr io.Writer, logger *slog.Logger) int {
	fs := flag.NewFlagSet("devices scan", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", ".", "коренева директорія")
	envPath := fs.String("env", ".env", "шлях до .env")
	asJSON := fs.Bool("json", false, "вивести JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	ctx := context.Background()
	svc, closeFn, err := loadDevicesService(ctx, *root, *envPath, wasFlagSet(fs, "env"))
	if err != nil {
		logger.Error("помилка ініціалізації", "err", err)
		return 1
	}
	defer closeFn()

	list, err := svc.Scan(ctx)
	if err != nil {
		logger.Error("помилка ADB scan", "err", err)
		return 1
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(list)
		return 0
	}
	_, _ = fmt.Fprintf(stdout, "Знайдено/оновлено пристроїв: %d\n", len(list))
	return runDevicesList([]string{"--root", *root}, stdout, stderr, logger)
}

func runDevicesList(args []string, stdout, stderr io.Writer, logger *slog.Logger) int {
	fs := flag.NewFlagSet("devices list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", ".", "коренева директорія")
	asJSON := fs.Bool("json", false, "вивести JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	ctx := context.Background()
	store, _, err := openMigratedStore(ctx, *root, "data/factory.db", false)
	if err != nil {
		logger.Error("помилка відкриття БД", "err", err)
		return 1
	}
	defer func() { _ = store.Close() }()

	devs, err := store.ListDevices(ctx)
	if err != nil {
		logger.Error("помилка списку пристроїв", "err", err)
		return 1
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(devs)
		return 0
	}
	tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tLABEL\tSERIAL\tMODEL\tSTATUS\tBATTERY\tTEMP\tACCOUNTS")
	for _, d := range devs {
		bat := "-"
		if d.BatteryPct != nil {
			bat = fmt.Sprintf("%d%%", *d.BatteryPct)
		}
		temp := "-"
		if d.TemperatureC != nil {
			temp = fmt.Sprintf("%.1fC", *d.TemperatureC)
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%d\n",
			d.ID, d.Label, d.Serial, d.Model, d.Status, bat, temp, len(d.Accounts))
	}
	_ = tw.Flush()
	return 0
}

func runDevicesDump(args []string, stdout, stderr io.Writer, logger *slog.Logger) int {
	fs := flag.NewFlagSet("devices dump", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", ".", "коренева директорія")
	envPath := fs.String("env", ".env", "шлях до .env")
	asJSON := fs.Bool("json", false, "вивести JSON")
	reordered := reorderFlagsBeforePositional(args, map[string]bool{"root": true, "env": true})
	if err := fs.Parse(reordered); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		_, _ = fmt.Fprintln(stderr, "Використання: factory devices dump [--json] <serial|id>")
		return 2
	}
	ctx := context.Background()
	svc, closeFn, err := loadDevicesService(ctx, *root, *envPath, wasFlagSet(fs, "env"))
	if err != nil {
		logger.Error("помилка ініціалізації", "err", err)
		return 1
	}
	defer closeFn()

	res, err := svc.DumpUI(ctx, fs.Arg(0))
	if err != nil {
		logger.Error("помилка dump_ui", "err", err)
		return 1
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(res)
		return 0
	}
	_, _ = fmt.Fprintf(stdout, "Скріншот: %s\nUI XML:   %s\n", res.Screenshot, res.XMLPath)
	return 0
}

func runDevicesScreen(args []string, stdout, stderr io.Writer, logger *slog.Logger) int {
	fs := flag.NewFlagSet("devices screen", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", ".", "коренева директорія")
	envPath := fs.String("env", ".env", "шлях до .env")
	reordered := reorderFlagsBeforePositional(args, map[string]bool{"root": true, "env": true})
	if err := fs.Parse(reordered); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		_, _ = fmt.Fprintln(stderr, "Використання: factory devices screen <serial|id>")
		return 2
	}
	ctx := context.Background()
	svc, closeFn, err := loadDevicesService(ctx, *root, *envPath, wasFlagSet(fs, "env"))
	if err != nil {
		logger.Error("помилка ініціалізації", "err", err)
		return 1
	}
	defer closeFn()

	target := strings.TrimSpace(fs.Arg(0))
	if dev, gErr := svc.Store.GetDevice(ctx, target); gErr == nil {
		target = dev.Serial
	}
	if err := devices.OpenScreen(ctx, *root, svc.Config, target); err != nil {
		logger.Error("не вдалося відкрити scrcpy", "err", err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "Запущено scrcpy для %s\n", target)
	return 0
}
