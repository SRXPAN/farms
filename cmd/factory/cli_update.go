package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"time"

	"farms/internal/update"
)

// runUpdate carries out a prepared update. The window starts it from a copy of the working core and closes.
func runUpdate(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "switch" && args[0] != "resume" {
		_, _ = fmt.Fprintln(stderr, "Використання: factory update switch|resume --root ТЕКА [--wait PID] [--patience 3m]")
		return 2
	}
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", "", "тека ферми")
	wait := fs.Int("wait", 0, "PID вікна, яке закриється перед заміною файлів")
	patience := fs.Duration("patience", 3*time.Minute, "скільки чекати на відповідь нової версії")
	if fs.Parse(args[1:]) != nil || fs.NArg() != 0 || *root == "" || *patience <= 0 {
		return 2
	}
	abs, err := filepath.Abs(*root)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 2
	}
	s := &update.Switch{Root: abs, Wait: *wait, Patience: *patience, Ports: [2]int{8080, 8099},
		Say: func(text string) { _, _ = fmt.Fprintln(stdout, time.Now().UTC().Format(time.RFC3339), text) }}
	do := s.Run
	if args[0] == "resume" {
		do = s.Resume
	}
	if err := do(context.Background()); err != nil { // a closed console or a signal must not leave half of a switch
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}
