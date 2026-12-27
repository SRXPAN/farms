package main

import (
	"context"
	"farms/internal/config"
	"farms/internal/pipeline"
	"farms/internal/publisher"
	"farms/internal/telegram"
	"flag"
	"fmt"
	"io"
)

func browserCommand(login bool, args []string, out, stderr io.Writer) int {
	fs := flag.NewFlagSet("camoufox", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", ".", "project root")
	env := fs.String("env", ".env", "config")
	var opts publisher.Options
	var due bool
	if login {
		if len(args) == 0 {
			fmt.Fprintln(stderr, "factory account login <account_id>")
			return 2
		}
		opts.Account, args = args[0], args[1:]
	} else {
		fs.BoolVar(&due, "due", false, "run scheduled posts")
		fs.BoolVar(&opts.DryRun, "dry-run", false, "plan only")
		fs.StringVar(&opts.Account, "account", "", "account ID")
		fs.StringVar(&opts.Visibility, "visibility", "", "private | unlisted | draft | public")
	}
	if fs.Parse(args) != nil || fs.NArg() != 0 || (!login && !due) {
		fs.Usage()
		return 2
	}
	fail := func(err error) int { fmt.Fprintln(stderr, err); return 1 }
	c, err := config.Load(resolveDoctorEnvPath(*root, *env, wasFlagSet(fs, "env")))
	if err != nil {
		return fail(err)
	}
	ctx := context.Background()
	store, lock, err := openMigratedStore(ctx, *root, "data/factory.db", false)
	if err != nil {
		return fail(err)
	}
	defer store.Close()
	svc := publisher.Service{Root: *root, Config: c, Store: store, LockPath: lock, Bot: telegram.FromConfig(c),
		Refresh: pipeline.EvidenceRefresh(pipeline.PassOptions{Root: *root, Config: c, Store: store})}
	if login {
		if err = svc.Login(ctx, opts.Account); err != nil {
			return fail(err)
		}
		fmt.Fprintln(out, "ACTIVE", opts.Account)
		return 0
	}
	report, err := svc.Run(ctx, opts)
	fmt.Fprintln(out, report.String())
	if err != nil {
		return fail(err)
	}
	return 0
}
