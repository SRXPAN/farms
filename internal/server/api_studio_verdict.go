package server

import (
	"context"
	"errors"
	"net/http"
	"time"

	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/pipeline"
)

func (s *Server) verdictRoutes() {
	s.mux.HandleFunc("POST /api/studio/recheck", s.handleRecheck)
	s.mux.HandleFunc("POST /api/variants/{id}/hold", s.handleHold)
	s.mux.HandleFunc("GET /api/variants/{id}/review", s.handleReview)
	s.mux.HandleFunc("GET /api/analytics/formats", s.handleFormats)
	s.mux.HandleFunc("GET /api/economics/videos", s.handleVideoCosts)
}

func (s *Server) handleReview(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !models.IsValidSafeID(id) {
		invalid(w)
		return
	}
	v, err := s.opts.Store.GetVariantView(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, errors.New("відео не знайдено"))
		return
	}
	review, err := pipeline.OpenReview(r.Context(), s.opts.Store, v)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, errors.New("звіт перевірки недоступний"))
		return
	}
	writeJSON(w, http.StatusOK, review)
}

// handleRecheck compares a finished file with its plan once more. Nothing is rendered or voiced again.
func (s *Server) handleRecheck(w http.ResponseWriter, r *http.Request) {
	var body struct {
		VariantID string `json:"variant_id"`
		Revision  string `json:"revision"`
	}
	if decodeJSON(r, &body) != nil || !models.IsValidSafeID(body.VariantID) {
		invalid(w)
		return
	}
	v, err := s.opts.Store.GetVariantView(r.Context(), body.VariantID)
	if err != nil {
		writeErr(w, http.StatusNotFound, errors.New("відео не знайдено"))
		return
	}
	if body.Revision == "" || pipeline.RemountRevision(v) != body.Revision {
		writeErr(w, http.StatusConflict, pipeline.ErrScriptChanged)
		return
	}
	opts, err := s.passOptions(true, false)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	snap, err := s.startJob("Перевірка "+v.ID, false, func(ctx context.Context) (*pipeline.RunSummary, string, error) {
		sum, err := pipeline.Recheck(ctx, opts, v.ID, body.Revision)
		return &sum, "Перевірку завершено", err
	})
	respondJob(w, snap, err)
}

// handleHold keeps a video in review, also when the farm or a person has already approved it.
func (s *Server) handleHold(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !models.IsValidSafeID(id) {
		invalid(w)
		return
	}
	if err := s.opts.Store.KeepInReview(r.Context(), id, time.Now()); err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	s.feed.add("info", "Відео лишено на перевірці: "+id)
	writeJSON(w, http.StatusOK, map[string]string{"status": string(models.VariantReviewBuffer)})
}

func (s *Server) handleFormats(w http.ResponseWriter, r *http.Request) {
	brand := r.URL.Query().Get("brand")
	if brand != "" && !models.IsValidSafeID(brand) {
		invalid(w)
		return
	}
	data, err := s.opts.Store.FormatResults(r.Context(), brand)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, errors.New("порівняння відео недоступне"))
		return
	}
	writeJSON(w, http.StatusOK, data)
}

func (s *Server) handleVideoCosts(w http.ResponseWriter, r *http.Request) {
	month := r.URL.Query().Get("month")
	if month == "" {
		month = time.Now().UTC().Format("2006-01")
	}
	data, err := s.opts.Store.AcceptedCost(r.Context(), month)
	if err != nil {
		invalid(w)
		return
	}
	writeJSON(w, http.StatusOK, data)
}

// approvalStatus tells a page that shows an older version from any other refusal.
func approvalStatus(err error) int {
	if errors.Is(err, db.ErrDecisionStale) || errors.Is(err, db.ErrDecisionStop) {
		return http.StatusConflict
	}
	return http.StatusBadRequest
}
