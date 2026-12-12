package server

import (
	"context"
	"fmt"
	"path/filepath"
	"time"

	"farms/internal/db"
	"farms/internal/scheduler"
)

func (s *Server) prepareLoop() {
	opts, err := s.passOptions(true, false)
	if err != nil {
		s.feed.add("warn", "Autopilot вимкнено: перевірте factory doctor")
		return
	}
	g, err := opts.Config.Growth()
	if err != nil {
		s.feed.add("warn", err.Error())
		return
	}
	s.loop = scheduler.New(opts, g, func(text string) { s.feed.add("warn", text); s.opts.Logger.Warn(text) })
}

// Daemon reuses Telegram, online backups, cleanup and scheduling without binding HTTP.
func (s *Server) Daemon(ctx context.Context) error {
	if s.loop == nil {
		return fmt.Errorf("перевірте налаштування через factory doctor")
	}
	owner, err := db.AcquireDaemonLock(filepath.Join(s.opts.Root, "data", "scheduler.lock"))
	if err != nil {
		return err
	}
	defer owner.Release()
	stop := s.startMaintenance(ctx)
	<-ctx.Done()
	stop()
	s.run.wait()
	return nil
}

func (s *Server) growthCommand(ctx context.Context, cmd string, args []string) string {
	switch cmd {
	case "/autopilot":
		if s.loop == nil {
			return "Перевірте factory doctor"
		}
		if len(args) != 1 || args[0] != "on" && args[0] != "off" {
			return "/autopilot on|off"
		}
		s.loop.Set(args[0] == "on")
		return "Autopilot " + args[0] + " до перезапуску"
	case "/reset":
		if len(args) != 1 {
			return "/reset <account_id>"
		}
		if err := s.opts.Store.ResetHealth(ctx, args[0], time.Now()); err != nil {
			return "Не вдалося зняти паузу"
		}
		return "Shield · HEALTHY"
	default:
		text, err := s.opts.Store.Stats(ctx)
		if err != nil {
			return "Аналітика недоступна"
		}
		return text
	}
}
