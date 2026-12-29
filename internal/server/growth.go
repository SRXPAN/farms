package server

import (
	"context"
	"errors"
	"fmt"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/scheduler"
)

func (s *Server) prepareLoop() {
	// The loop exists even before the first key is entered: it waits and starts working without a restart.
	opts, err := s.passOptions(false, false)
	if err != nil {
		s.feed.add("warn", "Autopilot вимкнено: перевірте factory doctor")
		return
	}
	g, err := opts.Config.Growth()
	if err != nil {
		s.feed.add("warn", err.Error())
		g = config.Growth{Tick: 5 * time.Minute, MinViews: 50}
	}
	if g.Persist {
		if saved, ok, err := s.opts.Store.GetRuntimeState(context.Background(), "autopilot_enabled"); err == nil && ok {
			g.Enabled = saved == "true"
		}
	}
	if saved, ok, err := s.opts.Store.GetRuntimeState(context.Background(), db.RestoredQueue); err != nil || ok && saved == "true" {
		g.Enabled = false // a person has not looked at the restored queue yet
	}
	loop := scheduler.New(opts, g, func(text string) { s.feed.add("warn", text); s.opts.Logger.Warn(text) })
	loop.Reload = s.usableConfig
	s.loop = loop
}

// usableConfig returns the present settings and the first reason why work cannot start with them.
func (s *Server) usableConfig() (config.Config, error) {
	cfg, err := s.loadConfig()
	if err != nil {
		return cfg, err
	}
	if errs := cfg.Validate(); len(errs) > 0 {
		return cfg, errs[0]
	}
	_, err = cfg.Growth()
	return cfg, err
}

// Daemon reuses Telegram, online backups, cleanup and scheduling without binding HTTP.
func (s *Server) Daemon(ctx context.Context) error {
	if _, err := s.usableConfig(); err != nil || s.loop == nil {
		return fmt.Errorf("перевірте налаштування через factory doctor: %w", err)
	}
	if s.opts.Owner == nil {
		owner, err := LockScheduler(s.opts.Root)
		if err != nil {
			return err
		}
		defer owner.Release()
	}
	stop := s.startMaintenance(ctx)
	<-ctx.Done()
	s.run.shutdown()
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
		if err := s.setAutopilot(ctx, args[0] == "on"); err != nil {
			return err.Error()
		}
		if s.loop.Settings.Persist {
			return "Autopilot " + args[0] + " (збережено)"
		}
		return "Autopilot " + args[0]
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

// setAutopilot saves the switch before applying it (AUTOPILOT_PERSIST), so a restart never comes
// back in a state the owner did not choose. A failed write changes nothing and is reported.
func (s *Server) setAutopilot(ctx context.Context, on bool) error {
	// Telegram and Workbench may toggle the same persisted switch concurrently.
	if on && s.loop.Reload != nil {
		if _, err := s.loop.Reload(); err != nil {
			return fmt.Errorf("спершу виправте налаштування: %w", err)
		}
	}
	s.autopilotMu.Lock()
	defer s.autopilotMu.Unlock()
	if s.loop.Settings.Persist {
		val := "false"
		if on {
			val = "true"
		}
		if err := s.opts.Store.SetRuntimeState(ctx, "autopilot_enabled", val, time.Now()); err != nil {
			return errors.New("не вдалося зберегти стан автопілота, перемикач не змінено")
		}
	}
	if on { // the owner has decided, the restored queue may go on
		if err := s.opts.Store.SetRuntimeState(ctx, db.RestoredQueue, "false", time.Now()); err != nil {
			return errors.New("не вдалося зберегти стан автопілота, перемикач не змінено")
		}
	}
	s.loop.Set(on)
	return nil
}
