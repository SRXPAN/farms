package server

import (
	"encoding/json"
	"errors"
	"farms/internal/db"
	"farms/internal/editorial"
	"farms/internal/pipeline"
	"farms/internal/research"
	"net/http"
	"strings"
	"time"
)

type researchInput struct {
	Brand    string            `json:"brand_id"`
	Topic    string            `json:"topic_id"`
	Query    string            `json:"topic_query"`
	Angle    string            `json:"story_angle"`
	Settings research.Settings `json:"settings"`
	Revision int64             `json:"revision"`
	Refresh  bool              `json:"refresh"`
}

func (s *Server) researchState(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	topic, err := s.opts.Store.GetTopic(r.Context(), q.Get("topic_id"))
	if err != nil || topic.BrandID != q.Get("brand_id") {
		writeErr(w, 404, errors.New("тему не знайдено"))
		return
	}
	state, err := s.opts.Store.ResearchState(r.Context(), topic.ID)
	if err != nil {
		writeErr(w, 500, errors.New("не вдалося прочитати стан"))
		return
	}
	if state.Revision == 0 {
		writeJSON(w, 200, map[string]any{"revision": 0})
		return
	}
	var cfg research.Settings
	var report research.Report
	if json.Unmarshal([]byte(state.Settings), &cfg) != nil || cfg.Validate() != nil || json.Unmarshal([]byte(state.Report), &report) != nil || !report.Valid() {
		writeErr(w, 500, errors.New("пошкоджено дані дослідження"))
		return
	}
	writeJSON(w, 200, map[string]any{"settings": cfg, "revision": state.Revision, "report": report})
}

// researchOff is the owner's explicit way back to the old route of one topic.
func (s *Server) researchOff(w http.ResponseWriter, r *http.Request) {
	var in researchInput
	if err := decodeJSON(r, &in); err != nil {
		writeErr(w, 400, err)
		return
	}
	topic, err := s.opts.Store.GetTopic(r.Context(), in.Topic)
	if err != nil || topic.BrandID != in.Brand {
		writeErr(w, 404, errors.New("тему не знайдено"))
		return
	}
	switch err = s.opts.Store.DropResearch(r.Context(), topic.ID, in.Revision); {
	case errors.Is(err, db.ErrResearchChanged):
		writeErr(w, 409, err)
	case err != nil:
		writeErr(w, 500, errors.New("не вдалося змінити дослідження"))
	default:
		writeJSON(w, 200, map[string]any{"revision": 0})
	}
}

func (s *Server) researchPreview(w http.ResponseWriter, r *http.Request) {
	var in researchInput
	if err := decodeJSON(r, &in); err != nil {
		writeErr(w, 400, err)
		return
	}
	angle, err := pipeline.CleanAngle(in.Angle)
	if err != nil || in.Brand == "" || in.Revision < 0 || (in.Topic == "") == (strings.TrimSpace(in.Query) == "") || len([]rune(in.Query)) > 120 || in.Topic == "" && in.Revision != 0 {
		writeErr(w, 400, errors.New("перевірте бренд, тему і задум"))
		return
	}
	if err = in.Settings.Validate(); err != nil {
		writeErr(w, 400, err)
		return
	}
	ctx := r.Context()
	opts, err := s.passOptions(false, false)
	if err != nil {
		writeErr(w, 400, errors.New("недоступні параметри джерел"))
		return
	}
	var topic db.Topic
	if in.Topic != "" {
		topic, err = opts.Store.GetTopic(ctx, in.Topic)
	} else {
		if _, err = opts.Store.GetBrandByID(ctx, in.Brand); err == nil {
			var created bool
			topic, created, err = opts.Store.EnsureTopic(ctx, in.Brand, in.Query, pipeline.DefaultTopicModifiers, time.Now())
			if err == nil && created {
				err = opts.Store.SetTopicGenre(ctx, topic.ID, editorial.Auto)
			}
		}
	}
	if err != nil || in.Brand != topic.BrandID {
		writeErr(w, 404, errors.New("тему не знайдено у бренді"))
		return
	}
	report, snap, err := pipeline.PreviewResearch(ctx, opts, topic, angle, in.Settings, in.Revision, in.Refresh)
	if errors.Is(err, db.ErrResearchChanged) {
		writeErr(w, 409, err)
		return
	}
	if err != nil {
		writeErr(w, 422, errors.New("не вдалося завершити дослідження, повторіть перевірку"))
		return
	}
	writeJSON(w, 200, map[string]any{"topic_id": topic.ID, "revision": snap.Revision, "report": report})
}
