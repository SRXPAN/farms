package server

import (
	"database/sql"
	"errors"
	"net/http"
	"time"

	"farms/internal/db"
	"farms/internal/models"
)

func (s *Server) producerGoal(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !models.IsValidSafeID(id) {
		invalid(w)
		return
	}
	var result db.GoalView
	var err error
	if r.Method == http.MethodPut {
		var change db.GoalChange
		if err = decodeJSON(r, &change); err != nil {
			writeErr(w, 400, err)
			return
		}
		result, err = s.opts.Store.SaveProducerGoal(r.Context(), id, change, time.Now())
	} else {
		result, err = s.opts.Store.GetProducerGoal(r.Context(), id, time.Now())
	}
	switch {
	case errors.Is(err, db.ErrGoalConflict):
		writeErr(w, 409, err)
	case errors.Is(err, sql.ErrNoRows):
		writeErr(w, 404, errors.New("Бренд або версію не знайдено."))
	case err != nil:
		writeErr(w, 400, err)
	default:
		writeJSON(w, 200, result)
	}
}
