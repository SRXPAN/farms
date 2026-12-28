package server

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/pipeline"
)

func (s *Server) producerTrials(w http.ResponseWriter, r *http.Request) {
	brand := r.PathValue("id")
	if !models.IsValidSafeID(brand) {
		invalid(w)
		return
	}
	now := time.Now()
	if r.Method == http.MethodPost {
		var req db.TrialRequest
		if err := decodeJSON(r, &req); err != nil {
			writeErr(w, 400, err)
			return
		}
		id, err := s.opts.Store.CreateProducerTrial(r.Context(), brand, req, now)
		switch {
		case errors.Is(err, db.ErrTrialConflict) || errors.Is(err, db.ErrPlanConflict):
			writeErr(w, 409, err)
		case err != nil:
			writeErr(w, 400, err)
		default:
			writeJSON(w, 200, map[string]string{"id": id})
		}
		return
	}
	list, err := s.opts.Store.ProducerTrials(r.Context(), brand, now)
	if err != nil {
		writeErr(w, 500, errors.New("Не вдалося прочитати експерименти."))
		return
	}
	writeJSON(w, 200, list)
}

func (s *Server) producerOrders(w http.ResponseWriter, r *http.Request) {
	brand, id := r.PathValue("id"), r.PathValue("order")
	if !models.IsValidSafeID(brand) || (id != "" && !models.IsValidSafeID(id)) {
		invalid(w)
		return
	}
	var err error
	var result any
	switch {
	case id == "":
		var approval db.ProducerApproval
		if err = decodeJSON(r, &approval); err == nil {
			result, err = s.opts.Store.ApproveProducerRows(r.Context(), brand, approval, time.Now())
		}
	case r.Method == http.MethodDelete:
		err = s.opts.Store.CancelProducerOrder(r.Context(), brand, id)
		result = map[string]bool{"ok": err == nil}
	default:
		opts, e := s.passOptions(true, false)
		if e != nil {
			writeErr(w, 400, e)
			return
		}
		snap, e := s.startJob("Draft · "+id, false, func(ctx context.Context) (*pipeline.RunSummary, string, error) {
			variant, e := pipeline.WriteProducerOrder(ctx, opts, brand, id)
			if e != nil {
				return nil, "", e
			}
			return nil, "Сценарій на перегляді · " + variant, nil
		})
		respondJob(w, snap, e)
		return
	}
	switch {
	case errors.Is(err, db.ErrPlanConflict):
		writeErr(w, 409, err)
	case errors.Is(err, sql.ErrNoRows):
		writeErr(w, 404, errors.New("Завдання не знайдено."))
	case err != nil:
		writeErr(w, 400, err)
	default:
		writeJSON(w, 200, result)
	}
}
