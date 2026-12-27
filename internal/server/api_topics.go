package server

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"

	"time"

	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/pipeline"
)

func (s *Server) topicRoutes() {
	s.mux.HandleFunc("GET /api/research", s.researchState)
	s.mux.HandleFunc("POST /api/research", s.researchPreview)
	s.mux.HandleFunc("POST /api/research/off", s.researchOff)
	s.mux.HandleFunc("GET /api/topics", s.handleTopics)
	s.mux.HandleFunc("POST /api/topics", s.handleTopicCreate)
	s.mux.HandleFunc("PATCH /api/topics/{id}", s.handleTopicUpdate)
	s.mux.HandleFunc("PUT /api/topics/{id}", s.handleTopicUpdate)
	s.mux.HandleFunc("GET /api/topics/{id}/shots", s.handleTopicShots)
	s.mux.HandleFunc("GET /api/topics/{id}/angles", s.handleTopicAngles)
	s.mux.HandleFunc("POST /api/topics/{id}/scout", s.handleTopicScout)
	s.mux.HandleFunc("POST /api/topics/{id}/generate", s.handleTopicGenerate)
	s.mux.HandleFunc("POST /api/topics/{id}/make", s.handleTopicMake)
	s.mux.HandleFunc("POST /api/videos/start", s.handleVideoStart)
	s.mux.HandleFunc("POST /api/shots/{id}/mark", s.handleShotMark)
	s.mux.HandleFunc("DELETE /api/shots/{id}", s.handleShotDelete)
	s.mux.HandleFunc("GET /media/shot/{id}/{kind}", s.handleShotMedia)
}

func (s *Server) handleTopics(w http.ResponseWriter, r *http.Request) {
	list, err := s.opts.Store.ListTopics(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	drafts, err := s.opts.Store.StoryDrafts(r.Context())
	if err != nil {
		writeErr(w, 500, err)
		return
	}
	previews, err := s.topicPreviews(r.Context())
	if err != nil {
		writeErr(w, 500, err)
		return
	}
	thumbs := make(map[string][]string, len(previews))
	for id, shots := range previews {
		for _, shot := range shots[:min(3, len(shots))] {
			thumbs[id] = append(thumbs[id], "/media/shot/"+shot+"/thumb")
		}
	}
	active, byBrand, err := s.canvasVideos(r.Context(), thumbs)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"topics": s.topicViews(r.Context(), list), "drafts": drafts, "previews": previews,
		"thumbnails": thumbs, "active_video": active, "active_by_brand": byBrand})
}

func (s *Server) handleTopicCreate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		BrandID   string   `json:"brand_id"`
		Query     string   `json:"query"`
		Modifiers []string `json:"modifiers"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	t, err := s.opts.Store.CreateTopic(r.Context(), body.BrandID, body.Query, body.Modifiers, time.Now())
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.feed.add("info", "Створено тему «"+t.Query+"» ("+t.Language+")")
	writeJSON(w, http.StatusCreated, t)
}

func (s *Server) handleTopicShots(w http.ResponseWriter, r *http.Request) {
	list, err := s.opts.Store.ListTopicShots(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	out := make([]shotPreview, len(list))
	for i, sh := range list {
		out[i] = shotPreview{sh, s.available(sh.FilePath), s.available(sh.ThumbPath)}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleTopicAngles(w http.ResponseWriter, r *http.Request) {
	list, err := s.opts.Store.ListTopicAngles(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, nonNil(list))
}

// handleTopicScout downloads clean footage, cuts silent shots and tags them with Gemini Vision.
func (s *Server) handleTopicScout(w http.ResponseWriter, r *http.Request) {
	t, err := s.opts.Store.GetTopic(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	opts, err := s.passOptions(true, false)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	snap, err := s.startJob("Scout «"+t.Query+"»", false, func(ctx context.Context) (*pipeline.RunSummary, string, error) {
		res, sErr := pipeline.ScoutTopic(ctx, opts, t.ID)
		sum := &pipeline.RunSummary{Warnings: res.Warnings}
		return sum, fmt.Sprintf("відео %d, нових планів %d: прийнято %d, брак %d, без оцінки %d",
			res.Videos, res.ShotsAdded, res.Clean, res.Rejected, res.Untagged), sErr
	})
	if err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusAccepted, snap)
}

// handleTopicMake finds footage if the topic lacks it, then writes and renders one video.
// With {"draft": true} it stops after the script, so the author can read it first.
func (s *Server) handleTopicMake(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Draft bool `json:"draft"`
	}
	if r.ContentLength != 0 && decodeJSON(r, &body) != nil {
		invalid(w)
		return
	}
	t, err := s.opts.Store.GetTopic(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	opts, err := s.passOptions(true, false)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := pipeline.ValidateTopicLanguage(r.Context(), opts, t); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	snap, err := s.startOrder(opts, t, pipeline.StoryOrder{Hold: body.Draft})
	respondJob(w, snap, err)
}

// A single draft can be held for editing before any TTS or rendering.
func (s *Server) handleTopicGenerate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Count  int    `json:"count"`
		Draft  bool   `json:"draft"`
		Genre  string `json:"genre"`
		Preset string `json:"duration_preset"`
		Show   string `json:"show_style"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	t, err := s.opts.Store.GetTopic(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	opts, err := s.passOptions(true, false)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := pipeline.ValidateTopicLanguage(r.Context(), opts, t); err != nil {
		writeErr(w, 400, err)
		return
	}
	if body.Genre != "" {
		s.startStory(w, r, opts, t, pipeline.StoryOrder{Genre: body.Genre, Preset: body.Preset, Style: body.Show, Count: body.Count, Hold: body.Draft})
		return
	}
	if body.Draft {
		if body.Count != 1 {
			invalid(w)
			return
		}
		snap, err := s.startOrder(opts, t, pipeline.StoryOrder{Hold: true})
		respondJob(w, snap, err)
		return
	}
	snap, err := s.startGenerate(opts, t, body.Count)
	if err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusAccepted, snap)
}

// handleShotMark stores a human verdict ({"clean": bool}) that Vision re-tagging never overrides.
func (s *Server) handleShotMark(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Clean bool `json:"clean"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := s.opts.Store.MarkTopicShot(r.Context(), r.PathValue("id"), body.Clean); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"clean": body.Clean})
}

// Acquire the same process lock as Scout/render, including the post-commit prune.
func (s *Server) handleShotDelete(w http.ResponseWriter, r *http.Request) {
	lock, err := db.AcquireDaemonLock(db.StageLockPath(s.opts.LockPath, db.StageProduce))
	if err != nil {
		writeErr(w, http.StatusConflict, errors.New("триває виробництво, повторіть після завершення"))
		return
	}
	defer lock.Release()
	sh, err := s.opts.Store.DeleteTopicShot(r.Context(), r.PathValue("id"))
	if errors.Is(err, sql.ErrNoRows) {
		writeErr(w, http.StatusNotFound, errors.New("шот не знайдено"))
		return
	}
	if errors.Is(err, db.ErrShotInUse) {
		writeErr(w, http.StatusConflict, err)
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if err := pipeline.PruneShotFiles(context.WithoutCancel(r.Context()), s.opts.Store, s.opts.Root, []db.TopicShot{sh}); err != nil {
		s.feed.add("warn", "Шот прибрано, частину файлів залишено на диску")
	}
	writeJSON(w, http.StatusOK, map[string]string{"deleted": sh.ID})
}

// handleShotMedia streams a shot's silent video or thumbnail, looked up by ID (never by path).
func (s *Server) handleShotMedia(w http.ResponseWriter, r *http.Request) {
	id, kind := r.PathValue("id"), r.PathValue("kind")
	if !models.IsValidSafeID(id) || (kind != "video" && kind != "thumb") {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	sh, err := s.opts.Store.GetTopicShot(r.Context(), id)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	p, ctype := sh.FilePath, "video/mp4"
	if kind == "thumb" {
		p, ctype = sh.ThumbPath, "image/jpeg"
	}
	s.serveProjectFile(w, r, p, ctype)
}

// serveProjectFile streams a file that must resolve inside temp/, outbox/ or data/ (Range-capable).
func (s *Server) serveProjectFile(w http.ResponseWriter, r *http.Request, p, ctype string) {
	full, err := s.safeProjectPath(p)
	if err != nil {
		http.Error(w, "forbidden path", http.StatusForbidden)
		return
	}
	f, err := os.Open(full)
	if err != nil {
		http.Error(w, "file not found", http.StatusNotFound)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		http.Error(w, "file not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, filepath.Base(full), st.ModTime(), f)
}
