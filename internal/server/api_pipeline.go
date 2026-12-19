package server

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/pipeline"
)

func (s *Server) handleSources(w http.ResponseWriter, r *http.Request) {
	list, err := s.opts.Store.ListSources(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	donors := make([]db.Source, 0, len(list))
	for _, src := range list {
		if src.OriginPlatform != db.TopicOrigin { // topic anchors live in the Topics tab
			donors = append(donors, src)
		}
	}
	writeJSON(w, http.StatusOK, donors)
}

// handleSourceAdd mirrors `factory source add <url>`.
func (s *Server) handleSourceAdd(w http.ResponseWriter, r *http.Request) {
	var body struct {
		URL string `json:"url"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	src, existed, err := s.opts.Store.AddOrGetSource(r.Context(), body.URL, time.Now())
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	msg := "Додано донора " + src.ID
	if existed {
		msg = "Донор уже є: " + src.ID + " (статус " + src.Status + ") — Re-fanout для нових брендів"
	}
	s.feed.add("info", msg)
	writeJSON(w, http.StatusOK, map[string]any{"existed": existed, "source": src})
}

func (s *Server) handleClips(w http.ResponseWriter, r *http.Request) {
	list, err := s.opts.Store.ListClipViews(r.Context(), 300)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, nonNil(list))
}

func (s *Server) handleVariants(w http.ResponseWriter, r *http.Request) {
	// Calendar entries can outlive the 300 most recent variants.
	if id := r.URL.Query().Get("preview_id"); id != "" {
		if !models.IsValidSafeID(id) {
			invalid(w)
			return
		}
		v, err := s.opts.Store.GetVariantView(r.Context(), id)
		if err != nil {
			writeErr(w, http.StatusNotFound, fmt.Errorf("відео не знайдено"))
			return
		}
		out, err := s.previews(r.Context(), []db.VariantView{v})
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	list, err := s.opts.Store.ListVariantViews(r.Context(), 300)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	out, err := s.previews(r.Context(), list)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleRunState(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.run.snapshot())
}

// handleRunStart launches one pipeline pass ({"dry_run": bool}) in the background. The pass takes
// data/factory.lock, so a concurrent `factory run` in a terminal is rejected instead of racing.
func (s *Server) handleRunStart(w http.ResponseWriter, r *http.Request) {
	var body struct {
		DryRun bool `json:"dry_run"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	opts, err := s.passOptions(!body.DryRun, body.DryRun)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	kind := "Run"
	if body.DryRun {
		kind = "Dry-Run"
	}
	snap, err := s.startJob(kind, body.DryRun, func(ctx context.Context) (*pipeline.RunSummary, string, error) {
		sum, rErr := pipeline.RunPass(ctx, opts)
		return &sum, runMessage(sum), rErr
	})
	if err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusAccepted, snap)
}

// handleRetry mirrors `factory retry [--force-reupload] <entity> <id>`.
func (s *Server) handleRetry(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Entity string `json:"entity"`
		ID     string `json:"id"`
		Force  bool   `json:"force"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	status, err := s.opts.Store.ManualRetry(r.Context(), strings.TrimSpace(body.Entity), strings.TrimSpace(body.ID), body.Force, time.Now())
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.feed.add("info", fmt.Sprintf("Retry %s/%s -> %s", body.Entity, body.ID, status))
	writeJSON(w, http.StatusOK, map[string]string{"status": status})
}

// handleRetryNow ends the retry backoff of a waiting job ({"entity","id"}) and runs it at once:
// a variant gets a targeted pass (only that variant), a source/clip a normal pipeline pass.
func (s *Server) handleRetryNow(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Entity string `json:"entity"`
		ID     string `json:"id"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if s.run.isRunning() {
		writeErr(w, http.StatusConflict, fmt.Errorf("дочекайтеся завершення поточної задачі"))
		return
	}
	opts, err := s.passOptions(true, false)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	body.Entity, body.ID = strings.TrimSpace(body.Entity), strings.TrimSpace(body.ID)
	status, err := s.opts.Store.BackoffStatus(r.Context(), body.Entity, body.ID, time.Now())
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	snap, err := s.startJob("Retry now "+body.ID, false, func(ctx context.Context) (*pipeline.RunSummary, string, error) {
		sum, rErr := pipeline.RetryJob(ctx, opts, body.Entity, body.ID)
		return &sum, runMessage(sum), rErr
	})
	if err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"status": status, "run": snap})
}
