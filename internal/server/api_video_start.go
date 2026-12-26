package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"farms/internal/db"
	"farms/internal/monetize"
	"farms/internal/pipeline"
)

// startOrder makes the videos of one launch. The names of the jobs are read by the UI: «Draft» stops
// at the text for its author, «Make» goes on to the finished video.
func (s *Server) startOrder(opts pipeline.PassOptions, t db.Topic, order pipeline.StoryOrder) (runSnapshot, error) {
	kind := "Make"
	if order.Hold {
		kind = "Draft"
	}
	return s.startJob(kind+" «"+t.Query+"»", false, func(ctx context.Context) (*pipeline.RunSummary, string, error) {
		gen, sum, err := pipeline.MakeOrder(ctx, opts, t.ID, order)
		if order.Hold {
			msg := "Текст готовий"
			if len(gen.Created) > 1 {
				msg = fmt.Sprintf("Готово текстів: %d", len(gen.Created))
			}
			return nil, msg, err
		}
		return &sum, fmt.Sprintf("сценаріїв %d, відрендерено %d", len(gen.Created), sum.VariantsRendered), err
	})
}

type videoOrder struct {
	BrandID    string `json:"brand_id"`
	TopicID    string `json:"topic_id"`    // an existing topic, or
	TopicQuery string `json:"topic_query"` // a name typed by hand: found or added
	StoryAngle string `json:"story_angle"`
	Mode       string `json:"mode"` // steps: the text waits for its author, auto: up to the finished video
	Count      int    `json:"count"`
	Preset     string `json:"duration_preset"`
}

// handleVideoStart is the form «Нове відео»: it finds or adds the topic and starts the work in one call.
func (s *Server) handleVideoStart(w http.ResponseWriter, r *http.Request) {
	var f videoOrder
	if err := decodeJSON(r, &f); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	angle, err := pipeline.CleanAngle(f.StoryAngle)
	switch {
	case err != nil:
	case f.Mode != "steps" && f.Mode != "auto":
		err = errors.New("режим має бути steps або auto")
	case f.Count < 1 || f.Count > pipeline.MaxOrderVideos:
		err = fmt.Errorf("кількість роликів має бути від 1 до %d", pipeline.MaxOrderVideos)
	case f.Preset != "" && monetize.PresetFor(f.Preset).ID != f.Preset:
		err = errors.New("невідомий формат відео")
	case f.TopicID == "" && strings.TrimSpace(f.TopicQuery) == "":
		err = errors.New("вкажіть тему")
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	// A busy farm refuses before the topic is added, so a failed launch leaves nothing behind.
	if s.run.snapshot().Running {
		respondJob(w, runSnapshot{}, errors.New("busy"))
		return
	}
	opts, err := s.passOptions(true, false)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	t, created, status, err := s.orderedTopic(r.Context(), opts, f)
	if err != nil {
		writeErr(w, status, err)
		return
	}
	snap, err := s.startOrder(opts, t, pipeline.StoryOrder{Angle: angle, Preset: f.Preset, Count: f.Count, Hold: f.Mode == "steps"})
	if err != nil {
		respondJob(w, snap, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"topic": t, "created": created, "run": snap})
}

// orderedTopic checks the language of the brand before it adds anything.
func (s *Server) orderedTopic(ctx context.Context, opts pipeline.PassOptions, f videoOrder) (t db.Topic, created bool, status int, err error) {
	if f.TopicID != "" {
		if t, err = s.opts.Store.GetTopic(ctx, f.TopicID); err != nil {
			return t, false, http.StatusNotFound, err
		}
		if f.BrandID != "" && f.BrandID != t.BrandID {
			return t, false, http.StatusBadRequest, errors.New("тема належить іншому бренду")
		}
		return t, false, http.StatusBadRequest, pipeline.ValidateTopicLanguage(ctx, opts, t)
	}
	brand, err := s.opts.Store.GetBrandByID(ctx, f.BrandID)
	if err != nil {
		return t, false, http.StatusBadRequest, errors.New("виберіть бренд")
	}
	if err = pipeline.ValidateTopicLanguage(ctx, opts, db.Topic{BrandID: brand.ID, Language: brand.Language}); err != nil {
		return t, false, http.StatusBadRequest, err
	}
	t, created, err = s.opts.Store.EnsureTopic(ctx, brand.ID, f.TopicQuery, pipeline.DefaultTopicModifiers, time.Now())
	if err == nil && created {
		s.feed.add("info", "Створено тему «"+t.Query+"» ("+t.Language+")")
	}
	return t, created, http.StatusBadRequest, err
}
