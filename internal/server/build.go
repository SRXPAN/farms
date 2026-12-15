package server

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime/debug"

	"farms/internal/db"
)

func LockScheduler(root string) (*db.DaemonLock, error) {
	lock, err := db.AcquireDaemonLock(filepath.Join(root, "data", "scheduler.lock"))
	if errors.Is(err, db.ErrDaemonAlreadyRunning) {
		return nil, errors.New("scheduler.lock зайнято. Зупиніть попередній UI або daemon (Ctrl+C) і повторіть запуск")
	}
	if err != nil {
		return nil, fmt.Errorf("scheduler.lock: %w", err)
	}
	return lock, nil
}

type BuildInfo struct {
	Commit   string `json:"git_commit"`
	Modified *bool  `json:"vcs_modified"`
}

func Build() (b BuildInfo) {
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			switch s.Key {
			case "vcs.revision":
				b.Commit = s.Value[:min(12, len(s.Value))]
			case "vcs.modified":
				dirty := s.Value == "true"
				b.Modified = &dirty
			}
		}
	}
	return b
}
