package server

import (
	"encoding/base64"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/pipeline"
	"farms/internal/rights"
	"farms/internal/staging"
)

func (s *Server) stageRoutes() {
	s.mux.HandleFunc("GET /api/studio/stage", s.handleStage)
	s.mux.HandleFunc("GET /api/studio/stage/videos", s.handleStageVideos)
	s.mux.HandleFunc("PUT /api/studio/stage", s.handleStageSave)
	s.mux.HandleFunc("POST /api/studio/stage/frame", s.handleStageFrame)
	s.mux.HandleFunc("POST /api/topics/{id}/illustration", s.handleIllustration)
	s.mux.HandleFunc("GET /api/rights/kinds", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, http.StatusOK, rights.Kinds()) })
}

func (s *Server) handleStage(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("variant")
	if !models.IsValidSafeID(id) {
		invalid(w)
		return
	}
	view, err := pipeline.OpenStage(r.Context(), s.opts.Store, s.opts.Root, id)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleStageVideos(w http.ResponseWriter, r *http.Request) {
	brand := r.URL.Query().Get("brand")
	if !models.IsValidSafeID(brand) {
		invalid(w)
		return
	}
	list, err := s.opts.Store.StageVideos(r.Context(), brand, 12)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"videos": list})
}

type stageOrder struct {
	VariantID string       `json:"variant_id"`
	Revision  string       `json:"revision"`
	Scene     int          `json:"scene"`
	Show      staging.Show `json:"show"`
}

func (o stageOrder) valid() bool { return models.IsValidSafeID(o.VariantID) && o.Scene > 0 }

// handleStageSave changes how one scene is shown. The text, its approval and the voice are not touched.
func (s *Server) handleStageSave(w http.ResponseWriter, r *http.Request) {
	var o stageOrder
	if decodeJSON(r, &o) != nil || !o.valid() || o.Revision == "" {
		invalid(w)
		return
	}
	lock, err := db.AcquireDaemonLock(db.StageLockPath(s.opts.LockPath, db.StageProduce))
	if err != nil {
		writeErr(w, http.StatusConflict, errors.New("дочекайтеся завершення виробництва"))
		return
	}
	defer lock.Release()
	if err := pipeline.SetShow(r.Context(), s.opts.Store, s.opts.Root, o.VariantID, o.Revision, o.Scene, o.Show, time.Now()); err != nil {
		writeErr(w, scriptStatus(err), err)
		return
	}
	s.feed.add("info", "Змінено вигляд сцени "+strconv.Itoa(o.Scene)+" у варіанті "+o.VariantID)
	view, err := pipeline.OpenStage(r.Context(), s.opts.Store, s.opts.Root, o.VariantID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleStageFrame draws one real frame with the renderer of the farm. Nothing is saved and no model is asked.
func (s *Server) handleStageFrame(w http.ResponseWriter, r *http.Request) {
	var o stageOrder
	if decodeJSON(r, &o) != nil || !o.valid() {
		invalid(w)
		return
	}
	payload, err := pipeline.StageFrame(r.Context(), s.opts.Store, s.opts.Root, o.VariantID, o.Scene, o.Show)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if !s.frameMu.TryLock() { // one drawing at a time keeps the farm quick
		writeErr(w, http.StatusConflict, errors.New("попередній кадр ще малюється"))
		return
	}
	defer s.frameMu.Unlock()
	if err := os.MkdirAll(filepath.Join(s.opts.Root, "temp"), 0o755); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	work, err := os.MkdirTemp(filepath.Join(s.opts.Root, "temp"), "frame_")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	defer os.RemoveAll(work)
	out, err := s.runLocal(r.Context(), models.StageRenderer, []string{"renderer", "ffmpeg_stable_ts"}, o.VariantID, work, payload)
	if err != nil || out.Result == nil || !out.Result.OK {
		why := errors.New("кадр не намальовано: спробуйте ще раз")
		if out.CoreErr == models.CoreErrInvalidMedia && out.ErrorReason != "" {
			why = errors.New(out.ErrorReason)
		}
		writeErr(w, http.StatusUnprocessableEntity, why)
		return
	}
	data := out.Result.Data
	img, err := os.ReadFile(filepath.Join(work, "frame.jpg"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, errors.New("кадр не прочитано"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"image": "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(img),
		"host": data["host"], "side": data["side"], "motion": data["motion"], "problem": data["problem"], "fallback": data["fallback"], "subtitle_top": data["subtitle_top"]})
}
