package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"farms/internal/analytics"
	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/pipeline"
)

func (s *Server) workbenchRoutes() {
	s.mux.HandleFunc("GET /api/autopilot", s.autopilot)
	s.mux.HandleFunc("POST /api/autopilot", s.autopilot)
	s.mux.HandleFunc("PUT /api/topics/{id}/autopilot", s.topicSettings)
	s.mux.HandleFunc("GET /api/channels", s.channels)
	s.mux.HandleFunc("POST /api/channels", s.channels)
	s.mux.HandleFunc("PUT /api/channels/{id}", s.channelAction)
	s.mux.HandleFunc("DELETE /api/channels/{id}", s.channelAction)
	s.mux.HandleFunc("POST /api/channels/poll", s.collectJob)
	s.mux.HandleFunc("POST /api/metrics/collect", s.collectJob)
	s.mux.HandleFunc("GET /api/analytics", s.insights)
	s.mux.HandleFunc("POST /api/publications/{id}/clicks", s.clicks)
	s.mux.HandleFunc("POST /api/accounts/{id}/reset-shield", s.resetShield)
	s.mux.HandleFunc("POST /api/reply", s.reply)
	s.mux.HandleFunc("GET /api/calendar", s.calendar)
	s.mux.HandleFunc("GET /api/variants/{id}/storyboard", s.storyboard)
	s.mux.HandleFunc("PUT /api/variants/{id}/storyboard", s.storyboard)
}

func invalid(w http.ResponseWriter) {
	writeErr(w, 400, errors.New("перевірте параметри запиту"))
}

func (s *Server) autopilot(w http.ResponseWriter, r *http.Request) {
	if r.Method == "POST" {
		var b struct {
			Action string `json:"action"`
		}
		if decodeJSON(r, &b) != nil {
			invalid(w)
			return
		}
		if !s.loop.Status().Online {
			writeErr(w, 409, errors.New("цикл UI недоступний, перевірте daemon і doctor"))
			return
		}
		switch b.Action {
		case "on", "off":
			if err := s.setAutopilot(r.Context(), b.Action == "on"); err != nil {
				writeErr(w, http.StatusConflict, err)
				return
			}
		case "tick":
			if !s.loop.Tick() {
				writeErr(w, 409, errors.New("цикл на паузі або вже працює"))
				return
			}
		default:
			invalid(w)
			return
		}
	}
	writeJSON(w, 200, s.loop.Status())
}

func (s *Server) topicSettings(w http.ResponseWriter, r *http.Request) {
	var b struct {
		On    *bool `json:"autopilot_enabled"`
		Posts int   `json:"posts_per_day"`
		Shots int   `json:"min_clean_shots"`
		Share bool  `json:"share_footage"`
	}
	id := r.PathValue("id")
	if !models.IsValidSafeID(id) || decodeJSON(r, &b) != nil || b.On == nil || b.Posts < 1 || b.Posts > 20 || b.Shots < 1 || b.Shots > 500 {
		invalid(w)
		return
	}
	if err := s.opts.Store.SetAutoTopic(r.Context(), id, *b.On, b.Posts, b.Shots, b.Share); err != nil {
		invalid(w)
		return
	}
	writeJSON(w, 200, b)
}

func (s *Server) channels(w http.ResponseWriter, r *http.Request) {
	if r.Method == "POST" {
		var b struct {
			Brand   string `json:"brand_id"`
			URL     string `json:"url"`
			Minutes int    `json:"poll_interval_min"`
		}
		bad := decodeJSON(r, &b) != nil
		if b.Minutes == 0 {
			b.Minutes = 180
		}
		if bad || !models.IsValidSafeID(b.Brand) || b.Minutes < 5 || b.Minutes > 10080 {
			invalid(w)
			return
		}
		if s.notHere(w, "source_link") {
			return
		}
		id, err := s.opts.Store.AddChannel(r.Context(), b.Brand, b.URL, b.Minutes)
		if err != nil {
			writeErr(w, 400, errors.New("перевірте бренд та HTTPS-адресу каналу YouTube або TikTok"))
			return
		}
		writeJSON(w, 201, map[string]string{"id": id})
		return
	}
	list, err := s.opts.Store.Channels(r.Context())
	if err != nil {
		writeErr(w, 500, errors.New("канали недоступні"))
		return
	}
	writeJSON(w, 200, nonNil(list))
}

func (s *Server) channelAction(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var b struct {
		Status string `json:"status"`
	}
	if r.Method == "DELETE" {
		if r.ContentLength != 0 && !emptyObject(r) {
			invalid(w)
			return
		}
		b.Status = "DELETE"
	} else if decodeJSON(r, &b) != nil || b.Status != "ACTIVE" && b.Status != "PAUSED" {
		invalid(w)
		return
	}
	if !models.IsValidSafeID(id) || s.opts.Store.SetChannel(r.Context(), id, b.Status) != nil {
		invalid(w)
		return
	}
	writeJSON(w, 200, b)
}

func emptyObject(r *http.Request) bool {
	var obj *struct{}
	return decodeJSON(r, &obj) == nil && obj != nil
}

func (s *Server) collectJob(w http.ResponseWriter, r *http.Request) {
	if !emptyObject(r) {
		invalid(w)
		return
	}
	o, err := s.passOptions(true, false)
	if err != nil {
		invalid(w)
		return
	}
	c := analytics.Collector{Root: o.Root, Lock: o.LockPath, Store: o.Store, Config: o.Config, Bot: o.Bot}
	poll := strings.HasSuffix(r.URL.Path, "/poll")
	name := "Метрики"
	if poll {
		name = "Канали"
	}
	snap, err := s.startJob(name, false, func(ctx context.Context) (*pipeline.RunSummary, string, error) {
		if poll {
			if e := c.PollNow(ctx); e != nil {
				return nil, "", errors.New("опитування не завершено, перевірте канали та factory.lock")
			}
			return nil, "Перевірку каналів завершено", nil
		}
		n, e := c.Collect(ctx)
		if e != nil {
			return nil, "", fmt.Errorf("оновлено %d, збір не завершено, перевірте конфігурацію та доступність відео", n)
		}
		return nil, fmt.Sprintf("Оновлено відео: %d", n), nil
	})
	respondJob(w, snap, err)
}

func respondJob(w http.ResponseWriter, snap runSnapshot, err error) {
	if err != nil {
		writeErr(w, 409, errors.New("зачекайте завершення поточної задачі"))
		return
	}
	writeJSON(w, 202, snap)
}

func (s *Server) insights(w http.ResponseWriter, r *http.Request) {
	data, err := s.opts.Store.Insights(r.Context(), time.Now())
	if err != nil {
		writeErr(w, 500, errors.New("аналітика недоступна"))
		return
	}
	writeJSON(w, 200, data)
}

func (s *Server) clicks(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Clicks *int64 `json:"clicks"`
	}
	id := r.PathValue("id")
	if !models.IsValidSafeID(id) || decodeJSON(r, &b) != nil || b.Clicks == nil || *b.Clicks < 0 || *b.Clicks > 9007199254740991 ||
		s.opts.Store.SaveMetric(r.Context(), id, db.Metric{}, b.Clicks, time.Now()) != nil {
		invalid(w)
		return
	}
	writeJSON(w, 200, b)
}

func (s *Server) resetShield(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !models.IsValidSafeID(id) || !emptyObject(r) || s.opts.Store.ResetHealth(r.Context(), id, time.Now()) != nil {
		invalid(w)
		return
	}
	writeJSON(w, 200, map[string]string{"status": "HEALTHY"})
}

func (s *Server) reply(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Comment string `json:"comment"`
	}
	if decodeJSON(r, &b) != nil || strings.TrimSpace(b.Comment) == "" || len([]rune(b.Comment)) > 2000 {
		invalid(w)
		return
	}
	opts, err := s.passOptions(true, false)
	if err != nil {
		invalid(w)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	text, err := pipeline.DraftReply(ctx, opts, b.Comment)
	if err != nil {
		writeErr(w, 503, errors.New("перевірте локальний LM Studio, маршрутизацію і factory.lock"))
		return
	}
	writeJSON(w, 200, map[string]string{"reply": text})
}

func (s *Server) calendar(w http.ResponseWriter, r *http.Request) {
	if day := r.URL.Query().Get("from"); day != "" {
		s.calendarWeek(w, r, day)
		return
	}
	start, e := time.Parse(time.RFC3339, r.URL.Query().Get("start"))
	end, f := time.Parse(time.RFC3339, r.URL.Query().Get("end"))
	if e != nil || f != nil || end.Sub(start) < 166*time.Hour || end.Sub(start) > 170*time.Hour {
		invalid(w)
		return
	}
	slots, err := s.opts.Store.Calendar(r.Context(), start, end)
	if err != nil {
		writeErr(w, 500, errors.New("календар недоступний"))
		return
	}
	writeJSON(w, 200, slots)
}

func (s *Server) storyboard(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !models.IsValidSafeID(id) {
		invalid(w)
		return
	}
	editor, err := pipeline.OpenStory(r.Context(), s.opts.Store, id)
	if err != nil {
		writeErr(w, 409, errors.New("кадрівка недоступна або вже запланована"))
		return
	}
	if r.Method == "GET" {
		preview, err := s.storyPreview(r.Context(), editor)
		if err != nil {
			writeErr(w, 500, errors.New("не вдалося перевірити кадри теми"))
			return
		}
		if v, err := s.opts.Store.GetVariantView(r.Context(), id); err == nil {
			preview.Text, _ = pipeline.ReadStoryText(r.Context(), s.opts.Store, v)
		}
		writeJSON(w, 200, preview)
		return
	}
	// "draft" checks and keeps the edit without voicing it.
	var body struct {
		pipeline.StoryEdit
		Draft bool `json:"draft"`
	}
	if decodeJSON(r, &body) != nil {
		invalid(w)
		return
	}
	v, err := s.opts.Store.GetVariantView(r.Context(), id)
	if err != nil {
		invalid(w)
		return
	}
	opts, err := s.optionsFor(v.ScriptJSON)
	if err != nil {
		writeErr(w, 400, err)
		return
	}
	plan, err := editor.Prepare(opts.Root, body.StoryEdit)
	if err != nil {
		writeErr(w, 400, err)
		return
	}
	if body.Draft {
		if err = plan.SaveDraft(r.Context(), s.opts.Store, time.Now()); err != nil {
			writeErr(w, 409, errors.New("дані змінилися, відкрийте відео знову"))
			return
		}
		writeJSON(w, 200, map[string]string{"variant_id": id})
		return
	}
	snap, err := s.startJob("Кадрівка "+id, false, func(ctx context.Context) (*pipeline.RunSummary, string, error) {
		sum, e := plan.Render(ctx, opts)
		if e != nil {
			return nil, "", e // the text is safe, the person needs the real reason
		}
		return &sum, runMessage(sum), nil
	})
	respondJob(w, snap, err)
}
