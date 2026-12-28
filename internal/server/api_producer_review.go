package server

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"time"

	"farms/internal/db"
	"farms/internal/models"
)

func (s *Server) producerPlan(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !models.IsValidSafeID(id) {
		invalid(w)
		return
	}
	var v db.PlanView
	var err error
	if r.Method == http.MethodPut {
		var change db.PlanChange
		if err = decodeJSON(r, &change); err == nil {
			v, err = s.opts.Store.ChangeProducerPlan(r.Context(), id, change, time.Now())
		}
	} else {
		v, err = s.opts.Store.ProducerPlans(r.Context(), id)
	}
	switch {
	case errors.Is(err, db.ErrPlanConflict):
		writeErr(w, 409, err)
	case errors.Is(err, sql.ErrNoRows):
		writeErr(w, 404, errors.New("Бренд не знайдено."))
	case err != nil:
		writeErr(w, 400, err)
	default:
		writeJSON(w, 200, v)
	}
}

func (s *Server) producerReview(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !models.IsValidSafeID(id) {
		invalid(w)
		return
	}
	params := r.URL.Query()
	at := time.Now()
	if raw := params.Get("at"); raw != "" {
		ts, err := time.Parse(time.RFC3339, raw)
		if err != nil || ts.After(at) {
			writeErr(w, 400, errors.New("Перевірте дату зрізу."))
			return
		}
		at = ts
	}
	hours := 24
	if val := params.Get("hours"); val != "" {
		hours, _ = strconv.Atoi(val)
	}
	metric := params.Get("metric")
	if metric == "" {
		metric = "views"
	}
	out, err := s.opts.Store.ProducerReviewAt(r.Context(), id, params.Get("account"), metric, hours, at)
	if err != nil {
		writeErr(w, 400, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) producerMemory(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !models.IsValidSafeID(id) {
		invalid(w)
		return
	}
	if r.Method == http.MethodPut {
		var note db.ProducerNote
		if err := decodeJSON(r, &note); err != nil {
			writeErr(w, 400, err)
			return
		}
		err := s.opts.Store.SaveProducerNote(r.Context(), id, note)
		switch {
		case errors.Is(err, db.ErrMemoryConflict):
			writeErr(w, 409, err)
		case errors.Is(err, sql.ErrNoRows):
			writeErr(w, 404, errors.New("Теми в цьому бренді немає."))
		case err != nil:
			writeErr(w, 400, err)
		default:
			writeJSON(w, 200, map[string]bool{"ok": true})
		}
		return
	}
	notes, err := s.opts.Store.ProducerMemory(r.Context(), id)
	if err != nil {
		writeErr(w, 500, errors.New("Не вдалося прочитати пам’ять бренду."))
		return
	}
	writeJSON(w, 200, notes)
}
