package server

import (
	"context"
	"fmt"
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
		text, err := digest.Text(ctx, s.opts.Store, s.opts.Root, time.Now())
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
	case "/topics", "/generate":
		topics, err := s.opts.Store.ListTopics(ctx)
		if err != nil {
			return "БД недоступна"
		}
		if cmd == "/topics" {
			var lines []string
			for _, t := range topics {
				lines = append(lines, fmt.Sprintf("%s · %s · %s · %d чистих (%s)", monetize.Slug(t.Query), t.BrandID, t.Query, t.ShotsClean, t.ID))
			}
			if len(lines) == 0 {
				return "Тем немає"
			}
			return strings.Join(lines, "\n")
		}
		if len(args) < 1 || len(args) > 2 {
			return "/generate <topic_slug> [1–5]"
		}
		count := 1
		if len(args) > 1 {
			count, err = strconv.Atoi(args[1])
			if err != nil || count < 1 || count > 5 {
				return "Кількість від 1 до 5"
			}
		}
		var target db.Topic
		for _, t := range topics {
			if t.ID == args[0] {
				target = t
				break
			}
			if monetize.Slug(t.Query) == strings.ToLower(args[0]) {
				if target.ID != "" {
					return "Неоднозначна тема. Вкажіть ID з /topics"
				}
				target = t
			}
		}
		if target.ID == "" {
			return "Тему не знайдено. /topics"
		}
		opts, err := s.passOptions(true, false)
		if err != nil {
			return "Перевірте налаштування у doctor"
		}
		_, err = s.startGenerate(opts, target, count)
		if err != nil {
			return "Черга зайнята"
		}
		return "Запит прийнято · " + target.Query
	case "/approve", "/reject":
		if len(args) != 1 {
			return cmd + " <variant_id>"
		}
		id := args[0]
		if cmd == "/approve" {
			if err := s.opts.Store.ApproveVariant(ctx, id, time.Now()); err != nil {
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
	return "/status /devices /topics /generate /approve /backup /cleanup /publish /stats /digest /autopilot /reset"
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

// startMake is the single button of the home page: footage when needed, then one finished video.
func (s *Server) startMake(opts pipeline.PassOptions, t db.Topic) (runSnapshot, error) {
	return s.startJob("Make «"+t.Query+"»", false, func(ctx context.Context) (*pipeline.RunSummary, string, error) {
		gen, sum, err := pipeline.MakeTopicVideo(ctx, opts, t.ID)
		return &sum, fmt.Sprintf("сценаріїв %d, відрендерено %d", len(gen.Created), sum.VariantsRendered), err
	})
}

// startDraft is the first half of startMake: the script waits for its author.
func (s *Server) startDraft(opts pipeline.PassOptions, t db.Topic) (runSnapshot, error) {
	return s.startJob("Draft «"+t.Query+"»", false, func(ctx context.Context) (*pipeline.RunSummary, string, error) {
		_, err := pipeline.DraftStory(ctx, opts, t.ID)
		return nil, "Текст готовий", err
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
