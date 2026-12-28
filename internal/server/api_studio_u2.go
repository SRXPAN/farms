package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/pipeline"
)

func (s *Server) studioU2Routes() {
	s.mux.HandleFunc("POST /api/shots/{id}/pin", s.handleShotPin)
	s.mux.HandleFunc("POST /api/topics/{id}/shots/upload", s.handleShotUpload)
	s.mux.HandleFunc("POST /api/topics/{id}/shots/clear-rejected", s.handleShotsClearRejected)
	s.mux.HandleFunc("POST /api/topics/{id}/shots/bulk", s.handleShotsBulk)
	s.mux.HandleFunc("POST /api/topics/{id}/text-scan", s.handleScanText)
	s.mux.HandleFunc("GET /api/studio/blacklist", s.handleStudioBlacklist)
	s.mux.HandleFunc("GET /api/studio/script/nearest", s.handleStudioScriptNearest)
	s.mux.HandleFunc("PUT /api/studio/script/scene", s.handleScriptSceneEdit)
}

type nearestTopicView struct {
	Title         string `json:"title"`
	SimilarityPct int    `json:"similarity_pct"`
	Method        string `json:"method"`
}

func (s *Server) nearestTopicForScript(r *http.Request, brandID, topicID, variantID, title, hook string) (*nearestTopicView, error) {
	ctx := r.Context()
	if strings.TrimSpace(title) == "" && strings.TrimSpace(hook) == "" {
		return nil, nil
	}
	var used []db.TopicAngle
	if topicID != "" {
		angles, err := s.opts.Store.ListTopicAngles(ctx, topicID)
		if err != nil {
			return nil, err
		}
		used = angles
	} else {
		topics, err := s.opts.Store.ListTopics(ctx)
		if err != nil {
			return nil, err
		}
		for _, t := range topics {
			if brandID != "" && t.BrandID != brandID {
				continue
			}
			angles, err := s.opts.Store.ListTopicAngles(ctx, t.ID)
			if err != nil {
				return nil, err
			}
			used = append(used, angles...)
		}
	}
	filtered := make([]db.TopicAngle, 0, len(used))
	for _, a := range used {
		if variantID != "" && a.VariantID == variantID {
			continue
		}
		filtered = append(filtered, a)
	}
	// The candidate is the variant's own angle, so both sides come from one model. A retitled draft has
	// no current vector and is compared by words.
	var candVec []float32
	usedVecs, err := pipeline.AngleVectors(ctx, s.opts.Store, brandID, used)
	if err != nil {
		usedVecs = nil
	}
	for _, a := range used {
		if variantID != "" && a.VariantID == variantID && strings.EqualFold(strings.TrimSpace(a.AngleTitle), strings.TrimSpace(title)) {
			candVec = usedVecs[a.ID]
		}
	}
	match := pipeline.FindNearestAngle(title, hook, filtered, candVec, usedVecs, pipeline.SemanticOpts{AllowReplication: false})
	if match == nil || match.SimilarityPct() <= 0 {
		return nil, nil
	}
	return &nearestTopicView{
		Title:         match.Title,
		SimilarityPct: match.SimilarityPct(),
		Method:        match.Method,
	}, nil
}

func (s *Server) handleStudioScriptNearest(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	brandID := strings.TrimSpace(q.Get("brand"))
	topicID := strings.TrimSpace(q.Get("topic"))
	variantID := strings.TrimSpace(q.Get("variant"))
	if (brandID != "" && !models.IsValidSafeID(brandID)) ||
		(topicID != "" && !models.IsValidSafeID(topicID)) ||
		(variantID != "" && !models.IsValidSafeID(variantID)) {
		invalid(w)
		return
	}
	title := strings.TrimSpace(q.Get("title"))
	hook := strings.TrimSpace(q.Get("hook"))
	if title == "" && hook == "" && variantID != "" {
		if v, err := s.opts.Store.GetVariantView(r.Context(), variantID); err == nil {
			var raw struct {
				Angle string `json:"angle_title"`
				Hook  string `json:"hook_text"`
			}
			_ = json.Unmarshal([]byte(v.ScriptJSON), &raw)
			title, hook = strings.TrimSpace(raw.Angle), strings.TrimSpace(raw.Hook)
			if brandID == "" {
				brandID = v.BrandID
			}
		}
	}
	nearest, err := s.nearestTopicForScript(r, brandID, topicID, variantID, title, hook)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"nearest_topic": nearest})
}

func (s *Server) handleShotPin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Pinned bool `json:"pinned"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := s.opts.Store.PinTopicShot(r.Context(), r.PathValue("id"), body.Pinned); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"pinned": body.Pinned})
}

func (s *Server) handleStudioBlacklist(w http.ResponseWriter, r *http.Request) {
	lang := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("lang")))
	lang = strings.SplitN(strings.ReplaceAll(lang, "_", "-"), "-", 2)[0]
	switch lang {
	case "en", "uk", "pl", "es", "de", "fr":
	default:
		lang = "en"
	}
	var terms []string
	if raw, err := os.ReadFile(filepath.Join(s.opts.Root, "config", "blacklist", lang+".json")); err == nil {
		var wrapped struct {
			Replacements map[string]string `json:"replacements"`
		}
		var m map[string]string
		switch {
		case json.Unmarshal(raw, &wrapped) == nil && len(wrapped.Replacements) > 0:
			for k := range wrapped.Replacements {
				terms = append(terms, k)
			}
		case json.Unmarshal(raw, &m) == nil:
			for k := range m {
				terms = append(terms, k)
			}
		default:
			_ = json.Unmarshal(raw, &terms)
		}
	}
	var refusals []string
	if raw, err := os.ReadFile(filepath.Join(s.opts.Root, "config", "sanity", "refusals_"+lang+".txt")); err == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			if t := strings.TrimSpace(line); t != "" && !strings.HasPrefix(t, "#") {
				refusals = append(refusals, t)
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"lang": lang, "blacklist": nonNil(terms), "refusals": nonNil(refusals)})
}

func (s *Server) handleScriptSceneEdit(w http.ResponseWriter, r *http.Request) {
	var body struct {
		VariantID string `json:"variant_id"`
		SceneIdx  *int   `json:"scene_idx"`
		Revision  string `json:"revision"`
		Narration string `json:"narration"`
		ShotID    string `json:"shot_id"`
		// A text written before its footage also says how to take a line and what it rests on.
		Stance string    `json:"stance"`
		Facts  *[]string `json:"facts"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	ctx := r.Context()
	source := body.Stance != "" || body.Facts != nil
	if !models.IsValidSafeID(body.VariantID) || body.SceneIdx == nil || *body.SceneIdx < 0 ||
		(strings.TrimSpace(body.Narration) == "" && body.ShotID == "" && !source) || len([]rune(body.Narration)) > 600 {
		invalid(w)
		return
	}
	editor, err := pipeline.OpenStory(ctx, s.opts.Store, body.VariantID)
	if err != nil || body.Revision != editor.Edit.Revision {
		writeErr(w, http.StatusConflict, errors.New("оновіть кадрівку, варіант змінився або вже запланований"))
		return
	}
	edit := editor.Edit
	if *body.SceneIdx >= len(edit.Scenes) {
		invalid(w)
		return
	}
	scene := &edit.Scenes[*body.SceneIdx]
	if (body.Narration == "" || strings.TrimSpace(body.Narration) == strings.TrimSpace(scene.Narration)) &&
		(body.ShotID == "" || body.ShotID == scene.ShotID) && !source {
		writeJSON(w, http.StatusOK, map[string]any{"variant_id": body.VariantID, "scene_idx": body.SceneIdx, "changed": false})
		return
	}
	if body.Narration != "" {
		scene.Narration = body.Narration
	}
	if body.ShotID != "" {
		scene.ShotID = body.ShotID
	}
	if scene.Stance = body.Stance; body.Facts != nil {
		scene.Facts = append([]string{}, *body.Facts...)
	}
	plan, err := editor.Prepare(s.opts.Root, edit)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err = plan.SaveDraft(ctx, s.opts.Store, time.Now()); err != nil {
		writeErr(w, http.StatusConflict, errors.New("кадрівка або доступні шоти змінилися"))
		return
	}
	s.feed.add("info", "Оновлено сцену у варіанті "+body.VariantID)
	writeJSON(w, http.StatusOK, map[string]any{"variant_id": body.VariantID, "scene_idx": body.SceneIdx, "changed": true})
}
