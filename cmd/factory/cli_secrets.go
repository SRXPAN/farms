package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"farms/internal/config"
	"farms/internal/vault"
)

// runSecrets shows and moves the keys without the window: for support and for the scripts of the background service.
// It prints names, never values.
func runSecrets(args []string, stdout, stderr io.Writer) int {
	action := "status"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		action, args = args[0], args[1:]
	}
	flags := flag.NewFlagSet("secrets", flag.ContinueOnError)
	flags.SetOutput(stderr)
	root := flags.String("root", ".", "коренева директорія")
	envPath := flags.String("env", ".env", "шлях до .env")
	dir := flags.String("dir", "", "тека для дії find")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	env := resolveDoctorEnvPath(*root, *envPath, wasFlagSet(flags, "env"))
	var names []string
	var err error
	done := ""
	switch action {
	case "status":
		return secretsStatus(env, stdout, stderr)
	case "find":
		return secretsFind(env, *dir, stdout, stderr)
	case "protect":
		names, err = config.Protect(env)
		done = "Захищено"
	case "unprotect":
		names, err = config.Unprotect(env)
		done = "Повернуто у відкритий файл"
	case "service-on", "service-off":
		var unlock func()
		if unlock, err = vault.Lock(env); err == nil {
			err = vault.ShareWithService(env, action == "service-on")
			unlock()
		}
		done = map[bool]string{true: "Фонова служба може користуватися ключами", false: "Фонова служба більше не має ключів"}[action == "service-on"]
	case "start-over":
		err = vault.SetAside(env)
		done = "Введіть ключі заново. Старий файл збережено"
	default:
		_, _ = fmt.Fprintln(stderr, "дії: status, find, protect, unprotect, service-on, service-off, start-over")
		return 2
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	if len(names) > 0 {
		done += ": " + strings.Join(names, ", ")
	}
	_, _ = fmt.Fprintln(stdout, done)
	return 0
}

func secretsStatus(env string, stdout, stderr io.Writer) int {
	cfg, err := config.Load(env)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	list := func(names []string) string {
		if len(names) == 0 {
			return "немає"
		}
		return strings.Join(names, ", ")
	}
	_, _ = fmt.Fprintf(stdout, "Захищено: %s\nВідкритим текстом: %s\nКопія для фонової служби: %s\n", list(cfg.ProtectedSecrets()), list(cfg.OpenSecrets()),
		map[bool]string{true: "є", false: "немає"}[vault.HasService(env)])
	if err := cfg.VaultError(); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

// secretsFind names the files of a folder that hold a key of this farm, before the folder goes to somebody else.
func secretsFind(env, dir string, stdout, stderr io.Writer) int {
	cfg, err := config.Load(env)
	if err == nil {
		err = cfg.VaultError()
	}
	if info, statErr := os.Stat(dir); err == nil && (statErr != nil || !info.IsDir()) {
		err = errors.New("вкажіть теку: --dir ТЕКА")
	}
	found := 0
	if err == nil {
		err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			for _, value := range cfg.SecretValues() {
				if len(value) >= 8 && bytes.Contains(raw, []byte(value)) {
					found++
					_, _ = fmt.Fprintln(stdout, path)
					break
				}
			}
			return nil
		})
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 2
	}
	return min(found, 1)
}
