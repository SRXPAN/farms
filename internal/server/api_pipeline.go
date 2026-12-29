package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/pipeline"
)

func (s *Server) handleSources(w http.ResponseWriter, r *http.Request) {
	donors, err := s.opts.Store.ListImports(r.Context()) // topic anchors live in the Topics tab
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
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
	if s.notHere(w, "source_link") {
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

// handleRunPreview tells what a pass would take into work, so a person decides with the numbers in sight.
func (s *Server) handleRunPreview(w http.ResponseWriter, r *http.Request) {
	brand := r.URL.Query().Get("brand_id")
	if brand != "" && !models.IsValidSafeID(brand) {
		invalid(w)
		return
	}
	view, err := pipeline.PreviewQueue(r.Context(), s.opts.Store, brand, time.Now())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleRunStart launches one pipeline pass in the background: of one brand, of one donor video, or of the whole farm.
// It makes videos and folders for the posts of the plan, and never adds posts to the plan. The pass takes
// data/factory.lock, so a concurrent `factory run` in a terminal is rejected instead of racing.
func (s *Server) handleRunStart(w http.ResponseWriter, r *http.Request) {
	var body struct {
		DryRun   bool   `json:"dry_run"`
		BrandID  string `json:"brand_id"`
		SourceID string `json:"source_id"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if body.BrandID != "" {
		if _, err := s.opts.Store.GetBrandByID(r.Context(), body.BrandID); err != nil {
			writeErr(w, http.StatusBadRequest, errors.New("бренд не знайдено, оновіть сторінку"))
			return
		}
	}
	opts, err := s.passOptions(!body.DryRun, body.DryRun)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	opts.NoPlan, opts.Brand = true, body.BrandID
	if body.SourceID != "" {
		opts.Sources = map[string]bool{body.SourceID: true}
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
	body.Entity, body.ID = strings.TrimSpace(body.Entity), strings.TrimSpace(body.ID)
	status, err := s.opts.Store.ManualRetry(r.Context(), body.Entity, body.ID, body.Force, time.Now())
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.feed.add("info", fmt.Sprintf("Retry %s/%s -> %s", body.Entity, body.ID, status))
	reply := map[string]any{"status": status}
	// No pass is needed for a ready text of an author: without a model there is none, so the work starts at once.
	if v, err := s.opts.Store.GetVariantView(r.Context(), body.ID); err == nil && body.Entity == "variant" && pipeline.IsOwnText(v.ScriptJSON) && !s.run.isRunning() {
		if opts, err := s.optionsFor(v.ScriptJSON); err == nil {
			if run, err := s.startOwn(v.ID, opts); err == nil {
				reply["run"] = run
			}
		}
	}
	writeJSON(w, http.StatusOK, reply)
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
	body.Entity, body.ID = strings.TrimSpace(body.Entity), strings.TrimSpace(body.ID)
	script := ""
	if body.Entity == "variant" {
		if v, err := s.opts.Store.GetVariantView(r.Context(), body.ID); err == nil {
			script = v.ScriptJSON
		}
	}
	opts, err := s.optionsFor(script)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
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
