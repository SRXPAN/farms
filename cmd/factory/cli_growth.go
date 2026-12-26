package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"farms/internal/analytics"
	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/events"
	"farms/internal/meta"
	"farms/internal/pipeline"
	"farms/internal/server"
	"farms/internal/telegram"
	"farms/internal/toolchain"
)

// growthHooks lets the Windows service observe readiness and drop the console log mirror.
type growthHooks struct {
	ready     func()
	logMirror io.Writer
}

func growthCLI(args []string, out, stderr io.Writer) int {
	if args[0] == "daemon" {
		if code, handled := runDaemonService(args); handled {
			return code
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return growthRun(ctx, growthHooks{logMirror: stderr}, args, out, stderr)
}

func growthRun(ctx context.Context, hooks growthHooks, args []string, out, stderr io.Writer) int {
	cmd := args[0]
	args = args[1:]
	if cmd != "daemon" && cmd != "reply" {
		if len(args) == 0 {
			return 2
		}
		cmd += " " + args[0]
		args = args[1:]
	}
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", ".", "project root")
	env := fs.String("env", ".env", "config")
	brand := fs.String("brand", "", "brand ID")
	url := fs.String("url", "", "channel URL")
	interval := fs.Int("interval", 60, "poll interval in minutes")
	posts := fs.Int("posts", 1, "daily topic slots")
	shots := fs.Int("shots", 8, "minimum clean shots")
	if fs.Parse(args) != nil {
		return 2
	}
	fail := func(err error) int { fmt.Fprintln(stderr, err); return 1 }
	abs, err := filepath.Abs(*root)
	if err != nil {
		return fail(err)
	}
	path := resolveDoctorEnvPath(abs, *env, wasFlagSet(fs, "env"))
	cfg, err := config.Load(path)
	if err != nil {
		return fail(err)
	}
	if cmd == "meta create" || cmd == "meta status" || cmd == "meta publish" {
		client, e := meta.New(cfg, fs.Arg(0))
		if e != nil {
			return fail(e)
		}
		var result string
		switch cmd {
		case "meta create":
			var data struct {
				VideoURL string `json:"video_url"`
				Caption  string `json:"caption"`
			}
			if fs.NArg() != 1 || json.NewDecoder(io.LimitReader(os.Stdin, 65536)).Decode(&data) != nil {
				return 2
			}
			result, e = client.Create(ctx, data.VideoURL, data.Caption)
		case "meta status":
			if fs.NArg() != 2 {
				return 2
			}
			result, e = client.Status(ctx, fs.Arg(1))
		case "meta publish":
			if fs.NArg() != 2 {
				return 2
			}
			result, e = client.Publish(ctx, fs.Arg(1))
		}
		if e != nil {
			return fail(e)
		}
		fmt.Fprintln(out, result)
		return 0
	}
	_ = toolchain.Resolve(abs).ActivateProcess()
	var owner *db.DaemonLock
	if cmd == "daemon" {
		owner, err = server.LockScheduler(abs)
		if err != nil {
			return fail(err)
		}
		defer owner.Release()
	}
	store, lock, err := openMigratedStore(ctx, abs, "data/factory.db", false)
	if err != nil {
		return fail(err)
	}
	defer store.Close()
	bot := telegram.FromConfig(cfg)
	logger, closer, e := events.NewLogger(filepath.Join(abs, "logs", "factory.log"), events.NewRedactor(cfg.SecretValues("META_ACCESS_TOKEN")...), hooks.logMirror)
	if e != nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	} else {
		defer closer.Close()
	}
	id := fs.Arg(0)
	switch cmd {
	case "daemon":
		if fs.NArg() != 0 {
			return 2
		}
		srv, e := server.New(server.Options{Owner: owner, Root: abs, EnvPath: path, Store: store, LockPath: lock, Logger: logger, Version: Version})
		if e != nil {
			return fail(e)
		}
		if hooks.ready != nil {
			// Daemon rejects an unusable configuration at once, so a service must not report Running before that.
			timer := time.AfterFunc(time.Second, hooks.ready)
			defer timer.Stop()
		}
		err = srv.Daemon(ctx)
	case "metrics collect":
		if fs.NArg() != 0 {
			return 2
		}
		c := analytics.Collector{Root: abs, Lock: lock, Store: store, Config: cfg, Bot: bot}
		var n int
		n, err = c.Collect(ctx)
		fmt.Fprintln(out, "Snapshots", n)
	case "metrics clicks":
		n, e := strconv.ParseInt(fs.Arg(1), 10, 64)
		if e != nil || n < 0 || fs.NArg() != 2 {
			return 2
		}
		err = store.SaveMetric(ctx, id, db.Metric{}, &n, time.Now())
	case "channel add":
		if fs.NArg() != 0 || *brand == "" || *url == "" {
			return 2
		}
		id, err = store.AddChannel(ctx, *brand, *url, *interval)
		if err == nil {
			fmt.Fprintln(out, id)
		}
	case "channel list":
		list, e := store.Channels(ctx)
		if e != nil {
			return fail(e)
		}
		for _, c := range list {
			fmt.Fprintln(out, c.ID, c.Brand, c.URL, c.Minutes, c.Last, c.Status)
		}
	case "topic auto":
		if fs.NArg() != 2 || fs.Arg(1) != "on" && fs.Arg(1) != "off" {
			return 2
		}
		err = store.SetAutoTopic(ctx, id, fs.Arg(1) == "on", *posts, *shots)
	case "shield status":
		list, e := store.Health(ctx, id)
		if e != nil {
			return fail(e)
		}
		for _, a := range list {
			fmt.Fprintln(out, a.ID, a.Status, a.Streak, a.Until)
		}
	case "shield reset":
		if fs.NArg() != 1 {
			return 2
		}
		err = store.ResetHealth(ctx, id, time.Now())
	case "reply":
		if fs.NArg() != 1 {
			return 2
		}
		var reply string
		reply, err = pipeline.DraftReply(ctx, pipeline.PassOptions{Root: abs, Store: store, LockPath: lock, Config: cfg, Logger: logger, Bot: bot}, id)
		if err == nil {
			fmt.Fprintln(out, reply)
		}
	default:
		return fail(errors.New("unknown subcommand"))
	}
	if err != nil {
		return fail(err)
	}
	return 0
}
