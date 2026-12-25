package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"farms/internal/backup"
	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/diskguard"
	"farms/internal/healthchecks"
	"farms/internal/telegram"
)

func maintenance(command string, args []string, out, stderr io.Writer) int {
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", ".", "project root")
	env := fs.String("env", ".env", "config")
	dry := false
	if command == "cleanup" {
		fs.BoolVar(&dry, "dry-run", false, "preview only")
	}
	if fs.Parse(args) != nil || fs.NArg() != 0 {
		return 2
	}
	fail := func(err error) int { fmt.Fprintln(stderr, err); return 1 }
	c, err := config.Load(resolveDoctorEnvPath(*root, *env, wasFlagSet(fs, "env")))
	if err != nil {
		return fail(err)
	}
	path := filepath.Join(*root, "data", "factory.db")
	if _, err = os.Stat(path); err != nil {
		return fail(err)
	}
	s, err := db.Open(path)
	if err != nil {
		return fail(err)
	}
	defer s.Close()
	ctx := context.Background()
	bot := telegram.FromConfig(c)
	if command == "backup" {
		name, err := backup.Create(ctx, s, *root, c.BackupKeepCount)
		if err != nil {
			bot.Notify(ctx, "backup", "Збій резервного копіювання SQLite", "")
			return fail(err)
		}
		if hc := healthchecks.FromConfig(c); hc != nil {
			if pErr := hc.PingBackup(ctx); pErr != nil {
				fmt.Fprintln(stderr, "Healthchecks:", pErr)
			}
		}
		fmt.Fprintln(out, name)
		return 0
	}
	r, err := diskguard.Cleanup(ctx, s, *root, filepath.Join(*root, "data", "factory.lock"), c, dry)
	if err != nil {
		return fail(err)
	}
	if dry {
		fmt.Fprint(out, "DRY RUN · ")
	}
	fmt.Fprintln(out, r.String())
	if r.Blocked && !dry {
		bot.Notify(ctx, "disk", "Disk Guard: недостатньо місця. "+r.String(), "")
		return fail(fmt.Errorf("Disk Guard: старт заблоковано"))
	}
	return 0
}
