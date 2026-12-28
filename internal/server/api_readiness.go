package server

import (
	"context"
	"net/http"
	"strings"
	"time"

	"farms/internal/components"
	"farms/internal/config"
	"farms/internal/diskguard"
	"farms/internal/pipeline"
)

type readinessAction struct {
	Label string `json:"label"`
	Route string `json:"route,omitempty"`
	Tab   string `json:"tab,omitempty"`
	Key   string `json:"key,omitempty"`
}

type readinessView struct {
	Goal         string          `json:"goal"`   // own_text | topic_ai | delivery
	Status       string          `json:"status"` // ready | blocked | checking
	Title        string          `json:"title"`
	Reason       string          `json:"reason,omitempty"`
	OptionalNote string          `json:"optional_note,omitempty"`
	NextAction   readinessAction `json:"next_action"`
	BackRoute    string          `json:"back_route"`
	ScopeKey     string          `json:"scope_key"`
	CheckedAt    string          `json:"checked_at"`
}

func (s *Server) readinessRoutes() {
	s.mux.HandleFunc("GET /api/readiness", s.handleReadiness)
}

func (s *Server) handleReadiness(w http.ResponseWriter, r *http.Request) {
	goal := r.URL.Query().Get("goal")
	if goal == "" {
		goal = "own_text"
	}
	if goal != "own_text" && goal != "topic_ai" && goal != "delivery" {
		invalid(w)
		return
	}
	brandID := r.URL.Query().Get("brand")
	language := r.URL.Query().Get("language")
	view := s.evaluateReadiness(r.Context(), goal, brandID, language)
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) evaluateReadiness(ctx context.Context, goal, brandID, language string) readinessView {
	now := time.Now().UTC().Format(time.RFC3339)
	out := readinessView{
		Goal:      goal,
		Status:    "ready",
		BackRoute: "videos",
		ScopeKey:  goal + "|" + brandID + "|" + language,
		CheckedAt: now,
	}

	if language == "" && brandID != "" {
		if b, err := s.opts.Store.GetBrandByID(ctx, brandID); err == nil {
			language = b.Language
		}
	}
	if language == "" {
		language = "uk-UA"
	}

	cfg, cfgErr := s.loadConfig()
	if s.setup != nil && components.MissingBase(s.opts.Root) != nil {
		out.Status = "blocked"
		out.Title = "Встановити компоненти"
		out.Reason = "Потрібні базові програми для локального монтажу"
		out.NextAction = readinessAction{Label: "Встановити компоненти", Tab: "setup"}
		return out
	}

	// Disk check applies to creating new videos; delivery should not duplicate an in-flight upload.
	if free, err := diskguard.FreeBytes(s.opts.Root); err == nil {
		minGB := 1.0
		if cfgErr == nil && cfg.DiskMinFreeGB > 0 {
			minGB = float64(cfg.DiskMinFreeGB)
		}
		if float64(free)/(1<<30) < minGB {
			out.Status = "blocked"
			if goal == "delivery" {
				out.Title = "Звільнити місце"
				out.Reason = "Перевірте диск перед новим відправленням. Уже розпочате не дублюється"
				out.NextAction = readinessAction{Label: "Відкрити сховище", Tab: "storage", Key: "disk"}
				return out
			}
			out.Title = "Звільнити місце"
			out.Reason = "Для збереження відео бракує місця на диску. Чернетка збережена"
			out.NextAction = readinessAction{Label: "Перевірити диск", Tab: "storage", Key: "disk"}
			return out
		}
	}

	hasVoice := cfgErr == nil && pipeline.OwnVoice(s.opts.Root, cfg, language) != ""
	hasModel := cfgErr == nil && modelConfigured(cfg)

	switch goal {
	case "own_text":
		if !hasVoice {
			out.Status = "blocked"
			out.Title = "Встановити голос"
			out.Reason = "Для обраної мови ще немає локального голосу"
			out.NextAction = readinessAction{Label: "Встановити голос", Tab: "setup", Key: "voice-" + strings.ToLower(strings.Split(language, "-")[0])}
			return out
		}
		out.Status = "ready"
		out.Title = "Можна створити відео"
		out.Reason = "Працює на цьому ПК без ключів і каналів"
		if !hasModel {
			out.OptionalNote = "Модель тексту не обов’язкова для власного тексту"
		}
		out.NextAction = readinessAction{Label: "Створити відео", Route: "videos/start"}
		return out

	case "topic_ai":
		if !hasModel {
			out.Status = "blocked"
			out.Title = "Підключити модель"
			out.Reason = "Для написання сценарію з теми потрібна локальна або хмарна модель"
			out.OptionalNote = "Власний текст працює і без моделі"
			out.NextAction = readinessAction{Label: "Підключити модель", Tab: "integrations", Key: "llm"}
			return out
		}
		if !hasVoice {
			out.Status = "ready"
			out.Title = "Можна написати сценарій"
			out.Reason = "Текст доступний, але для озвучки потрібен голос обраної мови"
			out.NextAction = readinessAction{Label: "Встановити голос", Tab: "setup"}
			return out
		}
		out.Status = "ready"
		out.Title = "Можна створити з теми"
		out.Reason = "Модель тексту й голос готові"
		out.NextAction = readinessAction{Label: "Створити відео", Route: "videos/start"}
		return out

	case "delivery":
		accounts, err := s.opts.Store.PublisherAccounts(ctx, brandID)
		if err != nil {
			out.Status = "checking"
			out.Title = "Перевіряємо канали"
			out.Reason = "Стан підключень ще оновлюється"
			out.NextAction = readinessAction{Label: "Перевірити знову", Tab: "integrations"}
			return out
		}
		if len(accounts) == 0 {
			out.Status = "ready"
			out.Title = "Канали не підключено"
			out.OptionalNote = "Додайте канал лише за бажання. Локальне збереження MP4 доступне завжди"
			out.NextAction = readinessAction{Label: "Додати канал", Tab: "integrations", Key: "meta:instagram"}
			return out
		}
		for _, a := range accounts {
			if a.AccountStatus == "NEEDS_HUMAN" || a.AccountStatus == "ACTION_REQUIRED" || a.AccountStatus == "NEEDS_LOGIN" || a.Session == "EXPIRED" {
				out.Status = "blocked"
				out.Title = "Відновити сесію"
				out.Reason = "Потрібно увійти в канал знову й перевірити адресата перед відправленням"
				out.NextAction = readinessAction{Label: "Відновити доступ", Tab: "integrations", Key: "meta:instagram"}
				return out
			}
		}
		out.Status = "ready"
		out.Title = "Канали готові"
		out.Reason = "Можна планувати відео після вашого схвалення"
		out.NextAction = readinessAction{Label: "Відкрити календар", Route: "videos/calendar"}
		return out
	}
	return out
}

func modelConfigured(cfg config.Config) bool {
	if cfg.LLMProvider == "" || strings.EqualFold(cfg.LLMProvider, "off") || strings.EqualFold(cfg.LLMProvider, "none") {
		return false
	}
	if strings.EqualFold(cfg.LLMProvider, "lmstudio") || strings.EqualFold(cfg.LLMProvider, "ollama") {
		return cfg.LLMModel != "" && !strings.Contains(strings.ToLower(cfg.LLMBaseURL), "127.0.0.1:9")
	}
	return cfg.LLMAPIKey != ""
}
