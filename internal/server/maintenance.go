package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"sync"
	"time"

	"farms/internal/backup"
	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/digest"
	"farms/internal/diskguard"
	"farms/internal/doctor"
	"farms/internal/healthchecks"
	"farms/internal/orchestrator"
	"farms/internal/pipeline"
	"farms/internal/telegram"
)

func (s *Server) maintenanceRoutes() {
	s.bot = telegram.Live(s.loadConfig).Keep(s.opts.Store)
	s.digest = digest.Loop{
		Store: s.opts.Store,
		Root:  s.opts.Root,
		Live: func() (config.Digest, bool) {
			c, err := s.loadConfig()
			if err != nil {
				return config.Digest{}, false
			}
			settings, _ := c.Digest()
			return settings, settings.Enabled && s.bot.Ready()
		},
		Send: func(ctx context.Context, text string) error {
			err := s.bot.Send(ctx, text)
			if telegram.KindOf(err) == telegram.Unsure {
				return digest.ErrUnsure
			}
			return err
		},
		Alert: func(ctx context.Context, msg string) { s.bot.Notify(ctx, "digest", msg, "") },
	}
	s.mux.HandleFunc("GET /api/maintenance", s.maintenanceInfo)
	s.mux.HandleFunc("GET /api/maintenance/storage", s.storageUsage)
	s.mux.HandleFunc("POST /api/maintenance/cache", s.clearCache)
	s.maintenanceOpsRoutes()
	s.copiesRoutes()
	s.telegramRoutes()
	for _, cmd := range []string{"backup", "cleanup"} {
		s.mux.HandleFunc("POST /api/"+cmd, func(w http.ResponseWriter, r *http.Request) {
			msg, err := s.maintain(r.Context(), cmd)
			if err != nil {
				writeErr(w, http.StatusConflict, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]string{"message": msg})
		})
	}
}

func (s *Server) maintenanceInfo(w http.ResponseWriter, r *http.Request) {
	last, err := backup.Latest(s.opts.Root)
	if err != nil {
		writeErr(w, 500, err)
		return
	}
	stamp := ""
	if !last.IsZero() {
		stamp = db.FormatTime(last)
	}
	free, err := diskguard.FreeBytes(s.opts.Root)
	if err != nil {
		writeErr(w, 500, err)
		return
	}
	c, err := s.loadConfig()
	if err != nil {
		writeErr(w, 500, err)
		return
	}
	leases, err := s.opts.Store.ListStageLeases(r.Context(), time.Now().UTC())
	if err != nil || leases == nil {
		leases = []db.StageLeaseInfo{}
	}
	asCtx, asCancel := context.WithTimeout(r.Context(), 3*time.Second)
	autostart := doctor.AutostartMode(asCtx, doctor.DefaultDepsForRoot(s.opts.Root))
	asCancel()
	gb := float64(free) / (1 << 30)
	writeJSON(w, 200, map[string]any{
		"telegram": s.bot.Status(), "last_backup": stamp, "backup_every_hours": c.BackupEvery().Hours(), "keep_copies": c.BackupKeepCount, "backups": recentSnapshots(s.opts.Root),
		"free_gb": gb, "total_gb": capacityGB(s.opts.Root), "min_free_gb": c.DiskMinFreeGB,
		"blocked":      gb < float64(c.DiskMinFreeGB),
		"stage_leases": leases, "leases_known": err == nil,
		"gpu_lock":  map[string]any{"active": orchestrator.GPUInUse(), "scope": "process"},
		"watchdog":  s.readWatchdogStatus(time.Now().UTC()),
		"singbox":   s.singboxStatus(),
		"autostart": autostart,
	})
}

func (s *Server) maintain(ctx context.Context, cmd string) (string, error) {
	defer s.invalidateStorage()
	c, err := s.loadConfig()
	if err != nil {
		return "", err
	}
	if cmd == "backup" {
		path, err := backup.Create(ctx, s.opts.Store, s.opts.Root, c.BackupKeepCount)
		if err != nil {
			if !errors.Is(err, db.ErrDaemonAlreadyRunning) {
				s.bot.Notify(ctx, "backup", "Збій резервного копіювання SQLite", "")
			}
			return "", err
		}
		synced, sErr := s.sendCopies(ctx, c, path)
		if sErr != nil {
			s.bot.Notify(ctx, "backup", "Збій зовнішньої синхронізації бекапу: "+sErr.Error(), "")
			return "", sErr
		}
		if hc := healthchecks.FromConfig(c); hc != nil {
			if pErr := hc.PingBackup(ctx); pErr != nil {
				s.feed.add("warn", "Healthchecks · "+pErr.Error())
			}
		}
		if synced > 0 {
			return "Створено та синхронізовано " + filepath.Base(path), nil
		}
		return "Створено " + filepath.Base(path), nil
	}
	report, err := diskguard.Cleanup(ctx, s.opts.Store, s.opts.Root, s.opts.LockPath, c, false)
	if err != nil {
		return "", err
	}
	for _, w := range report.Warnings {
		s.feed.add("warn", "Disk Guard: "+w)
		s.bot.Notify(ctx, "disk:growth", "Disk Guard · "+w, "")
	}
	if report.Blocked {
		msg := "Disk Guard: старт заблоковано. " + report.String()
		s.bot.Notify(ctx, "disk", msg, "")
		return "", errors.New(msg)
	}
	return report.String(), nil
}

// recoverStartup runs before cleanup and before the first autopilot cycle.
func (s *Server) recoverStartup(ctx context.Context) {
	r, err := pipeline.RecoverStartup(ctx, pipeline.PassOptions{Root: s.opts.Root, Store: s.opts.Store, LockPath: s.opts.LockPath, Bot: s.bot})
	if err != nil {
		s.feed.add("error", "Відновлення після перезапуску: "+err.Error())
		return
	}
	if r.Jobs+r.Topics+r.Check > 0 {
		s.feed.add("warn", fmt.Sprintf("Відновлено після перезапуску: задач %d, тем %d, перевірити у Studio %d", r.Jobs, r.Topics, r.Check))
	}
}

// Start only after binding the HTTP listener. Join workers before closing SQLite.
func (s *Server) startMaintenance(parent context.Context) func() {
	ctx, cancel := context.WithCancel(parent)
	stopSingBox := s.startSingBoxGateway(ctx)
	var wg sync.WaitGroup
	spawn := func(fn func()) { wg.Add(1); go func() { defer wg.Done(); fn() }() }
	ready := make(chan struct{})
	if s.loop != nil {
		spawn(func() {
			select {
			case <-ctx.Done():
				return
			case <-ready:
				s.loop.Run(ctx)
			}
		})
	}
	spawn(func() { s.bot.Poll(ctx, s.telegramDesk()) })
	spawn(func() { s.digest.Run(ctx) })
	spawn(func() { s.cloud.Run(ctx) })
	spawn(func() {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		var cleaned time.Time
		var startup sync.Once
		s.recoverStartup(ctx)
		for ctx.Err() == nil {
			if time.Since(cleaned) >= 24*time.Hour {
				if _, err := s.maintain(ctx, "cleanup"); err == nil {
					cleaned = time.Now()
				} else if !errors.Is(err, db.ErrDaemonAlreadyRunning) {
					s.feed.add("warn", err.Error())
				}
			}
			s.renewKeys(ctx, time.Now())
			go s.updates.Look(24 * time.Hour) // it sends nothing about the farm and installs nothing
			last, err := backup.Latest(s.opts.Root)
			if err == nil && time.Since(last) >= s.backupEvery() {
				var msg string
				msg, err = s.maintain(ctx, "backup")
				if err == nil {
					s.feed.add("info", msg)
				}
			}
			if err != nil {
				s.feed.add("error", fmt.Sprintf("Backup: %v", err))
				s.bot.Notify(ctx, "backup", "Збій резервного копіювання SQLite", "")
			}
			startup.Do(func() { close(ready) })
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	})
	return func() { cancel(); s.shutdownWatchdog(); stopSingBox(); wg.Wait() }
}
