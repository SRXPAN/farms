package server

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"farms/internal/backup"
	"farms/internal/db"
	"farms/internal/digest"
	"farms/internal/diskguard"
	"farms/internal/doctor"
	"farms/internal/monetize"
	"farms/internal/pipeline"
	"farms/internal/publisher"
)

func (s *Server) command(ctx context.Context, cmd string, args []string) string {
	switch cmd {
	case "/digest":
		text, err := s.digestText(ctx)
		if err != nil {
			return "Звіт недоступний"
		}
		return text
	case "/autopilot", "/stats", "/reset":
		return s.growthCommand(ctx, cmd, args)
	case "/publish":
		if len(args) != 0 {
			return "/publish"
		}
		if _, err := s.browserJob("", publisher.Options{}); err != nil {
			return err.Error()
		}
		return "Перевіряю заплановані публікації Camoufox"
	case "/status":
		return s.summary(ctx)
	case "/devices":
		return s.devicesSummary(ctx)
	case "/topics":
		topics, err := s.opts.Store.ListTopics(ctx)
		if err != nil {
			return "БД недоступна"
		}
		var lines []string
		for _, t := range topics {
			lines = append(lines, fmt.Sprintf("%s · %s · %s · %d чистих (%s)", monetize.Slug(t.Query), t.BrandID, t.Query, t.ShotsClean, t.ID))
		}
		if len(lines) == 0 {
			return "Тем немає"
		}
		return strings.Join(lines, "\n")
	case "/generate":
		target, count, problem := s.topicFor(ctx, args)
		if problem != "" {
			return problem
		}
		opts, err := s.passOptions(true, false)
		if err != nil {
			return "Перевірте налаштування у doctor"
		}
		if _, err = s.startGenerate(opts, target, count); err != nil {
			return "Черга зайнята"
		}
		return "Запит прийнято · " + target.Query
	case "/approve", "/reject":
		if len(args) != 1 && (cmd != "/approve" || len(args) != 2) {
			return cmd + " <variant_id>"
		}
		id := args[0]
		if cmd == "/approve" {
			var seen int64 // the check of the question, see telegramBind
			if len(args) == 2 {
				seen, _ = strconv.ParseInt(args[1], 10, 64)
			}
			err := s.opts.Store.ApproveReviewed(ctx, id, time.Now(), false, seen)
			if errors.Is(err, db.ErrDecisionStale) {
				return "Відео змінилося після запитання. Перегляньте його й надішліть команду ще раз"
			}
			if err != nil {
				v, e := s.opts.Store.GetVariantView(ctx, id)
				if e != nil || v.Status != "READY" {
					return "Не вдалося схвалити варіант"
				}
			}
			return "READY · " + id
		}
		lock, err := db.AcquireDaemonLock(s.opts.LockPath)
		if err != nil {
			return "Черга зайнята"
		}
		defer lock.Release()
		if s.opts.Store.RejectVariant(ctx, id, time.Now()) != nil {
			return "Відхилення недоступне. Перевірте статус та публікації"
		}
		return "QUARANTINE · " + id
	case "/backup", "/cleanup":
		msg, err := s.maintain(ctx, cmd[1:])
		if err != nil {
			return "Операцію не виконано. Перевірте Workbench і factory.lock"
		}
		return msg
	}
	return strings.Join(append(slices.Clone(telegramViews), telegramChanges...), " ")
}

// digestText is the report with the clock of the owner.
func (s *Server) digestText(ctx context.Context) (string, error) {
	now := time.Now()
	if cfg, err := s.loadConfig(); err == nil {
		d, _ := cfg.Digest()
		now = d.Now(now)
	}
	return digest.Text(ctx, s.opts.Store, s.opts.Root, now)
}

func (s *Server) devicesSummary(ctx context.Context) string {
	devs, err := s.opts.Store.ListDevices(ctx)
	if err != nil {
		return "БД недоступна"
	}
	if len(devs) == 0 {
		return "Android-пристроїв ще немає. Запустіть Scan у вкладці Devices або factory devices scan"
	}
	lines := make([]string, 0, len(devs))
	for _, d := range devs {
		bat := "—"
		if d.BatteryPct != nil {
			bat = fmt.Sprintf("%d%%", *d.BatteryPct)
		}
		temp := "—"
		if d.TemperatureC != nil {
			temp = fmt.Sprintf("%.1f°C", *d.TemperatureC)
		}
		line := fmt.Sprintf("%s (%s) · %s · %s · %s", d.Label, d.Serial, d.Status, bat, temp)
		if d.LastError != "" {
			line += " · " + d.LastError
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

func (s *Server) startGenerate(opts pipeline.PassOptions, t db.Topic, count int) (runSnapshot, error) {
	return s.startJob("Generate «"+t.Query+"»", false, func(ctx context.Context) (*pipeline.RunSummary, string, error) {
		gen, sum, err := pipeline.GenerateAndRender(ctx, opts, t.ID, count)
		msg := fmt.Sprintf("сценаріїв %d, відрендерено %d — дивіться Outbox & Preview", len(gen.Created), sum.VariantsRendered)
		if err != nil {
			s.bot.Notify(ctx, "generate:"+t.ID, "Не вдалося завершити генерацію · "+t.Query, "")
		}
		return &sum, msg, err
	})
}

func (s *Server) summary(ctx context.Context) string {
	rep, err := s.opts.Store.GetStatusReport(ctx, s.opts.LockPath)
	if err != nil {
		return "БД недоступна"
	}
	free, err := diskguard.FreeBytes(s.opts.Root)
	if err != nil {
		return "Диск недоступний"
	}
	last, err := backup.Latest(s.opts.Root)
	date := "немає"
	if err != nil {
		date = "помилка"
	} else if !last.IsZero() {
		date = last.Format(time.RFC3339)
	}
	// Use local doctor checks only. A status request should not synthesize audio or call LLMs.
	deps := doctor.DefaultDepsForRoot(s.opts.Root)
	checks := doctor.LocalStatus(deps, s.opts.Root, s.opts.EnvPath)
	health := "OK"
	for _, c := range checks {
		if c.Status == doctor.StatusFAIL {
			health = "FAIL " + c.Name
			break
		}
	}
	var queue []string
	for _, name := range []string{"sources", "source_clips", "variants", "publications"} {
		for state, n := range rep.Counts[name] {
			queue = append(queue, fmt.Sprintf("%s %s %d", name, state, n))
		}
	}
	return fmt.Sprintf("Doctor (локально) %s · активний %t\nДиск %.1f GiB · backup %s\n%s", health, rep.DaemonRunning, float64(free)/(1<<30), date, strings.Join(queue, "\n"))
}
