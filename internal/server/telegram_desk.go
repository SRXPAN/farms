package server

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"farms/internal/db"
	"farms/internal/monetize"
	"farms/internal/telegram"
	"farms/internal/verdict"
)

// The commands of the bot. A look needs a permission to look, a change needs a permission to control and a button under the
// words of telegramAsk.
var (
	telegramViews   = []string{"/status", "/devices", "/topics", "/stats", "/digest"}
	telegramChanges = []string{"/generate", "/approve", "/reject", "/publish", "/autopilot", "/reset", "/backup", "/cleanup"}
)

func (s *Server) telegramDesk() telegram.Desk {
	return telegram.Desk{Views: telegramViews, Changes: telegramChanges, Run: s.command, Ask: s.telegramBind}
}

// telegramBind adds the check of the video to an approval, so a video assembled after the question is not approved by it.
func (s *Server) telegramBind(ctx context.Context, cmd string, args []string) (question string, bound []string, problem string) {
	var check *db.Decision
	if cmd == "/approve" && len(args) == 1 {
		var err error
		if check, err = s.opts.Store.VideoDecision(ctx, args[0]); err != nil {
			return "", nil, "БД недоступна"
		}
	}
	question, problem = s.telegramAsk(ctx, cmd, args)
	if check == nil || question == "" {
		return question, args, problem
	}
	if check.State == verdict.Stop {
		return "", nil, "Контроль зупинив це відео. Перегляньте причини у програмі."
	}
	return fmt.Sprintf("%s Оцінка перевірки: %d зі 100.", question, check.Score), []string{args[0], strconv.FormatInt(check.ID, 10)}, ""
}

// telegramAsk says what exactly will change. A command that cannot be carried out gets its reason and no button.
func (s *Server) telegramAsk(ctx context.Context, cmd string, args []string) (question, problem string) {
	switch cmd {
	case "/generate":
		target, count, problem := s.topicFor(ctx, args)
		if problem != "" {
			return "", problem
		}
		return fmt.Sprintf("Створити відео на тему «%s»? Кількість: %d. Модель тексту може бути платною.", target.Query, count), ""
	case "/approve", "/reject":
		if len(args) != 1 {
			return "", cmd + " <variant_id>"
		}
		v, err := s.opts.Store.GetVariantView(ctx, args[0])
		if err != nil {
			return "", "Такого відео немає"
		}
		name := "«" + variantTitle(v) + "» · " + v.BrandName + " · " + v.ID
		if cmd == "/approve" {
			return "Схвалити відео " + name + "? Після цього його можна публікувати.", ""
		}
		return "Відхилити відео " + name + "? Його буде знято з черги, файли лишаться.", ""
	case "/publish":
		if len(args) != 0 {
			return "", cmd
		}
		due, err := s.opts.Store.ListDueAutoPublications(ctx, "", "")
		if err != nil {
			return "", "БД недоступна"
		}
		return fmt.Sprintf("Опублікувати зараз відео, час яких настав? У черзі: %d.", len(due)), ""
	case "/autopilot":
		switch {
		case slices.Equal(args, []string{"on"}):
			return "Увімкнути автопілот? Програма сама створюватиме й публікуватиме відео за вашими темами.", ""
		case slices.Equal(args, []string{"off"}):
			return "Вимкнути автопілот? Нові відео не створюватимуться, доки ви його не ввімкнете.", ""
		}
		return "", "/autopilot on|off"
	case "/reset":
		if len(args) != 1 {
			return "", "/reset <account_id>"
		}
		return "Зняти захисну паузу з каналу " + args[0] + "? Публікації на ньому продовжаться.", ""
	case "/backup":
		return "Створити резервну копію бази?", ""
	case "/cleanup":
		return "Видалити застарілі тимчасові файли й уже опубліковані пакети?", ""
	}
	return "", "Невідома команда"
}

func variantTitle(v db.VariantView) string {
	var script struct {
		Hook  string `json:"hook_text"`
		Angle string `json:"angle_title"`
	}
	_ = json.Unmarshal([]byte(v.ScriptJSON), &script)
	if title := strings.TrimSpace(script.Hook); title != "" {
		return title
	}
	if title := strings.TrimSpace(script.Angle); title != "" {
		return title
	}
	return "без назви"
}

// topicFor finds the topic of /generate by its ID or short name.
func (s *Server) topicFor(ctx context.Context, args []string) (target db.Topic, count int, problem string) {
	if len(args) < 1 || len(args) > 2 {
		return target, 0, "/generate <topic_slug> [1–5]"
	}
	count = 1
	if len(args) > 1 {
		n, err := strconv.Atoi(args[1])
		if err != nil || n < 1 || n > 5 {
			return target, 0, "Кількість від 1 до 5"
		}
		count = n
	}
	topics, err := s.opts.Store.ListTopics(ctx)
	if err != nil {
		return target, 0, "БД недоступна"
	}
	for _, t := range topics {
		if t.ID == args[0] {
			return t, count, ""
		}
		if monetize.Slug(t.Query) == strings.ToLower(args[0]) {
			if target.ID != "" {
				return db.Topic{}, 0, "Неоднозначна тема. Вкажіть ID з /topics"
			}
			target = t
		}
	}
	if target.ID == "" {
		return target, 0, "Тему не знайдено. /topics"
	}
	return target, count, ""
}
