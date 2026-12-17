package server

import (
	"net/http"
	"time"

	"farms/internal/db"
)

// handleAccountLimits edits the limits that POST /api/accounts sets once. Slots that are
// already scheduled keep their time.
func (s *Server) handleAccountLimits(w http.ResponseWriter, r *http.Request) {
	var body db.AccountLimits
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := s.opts.Store.SetAccountLimits(r.Context(), r.PathValue("id"), body, time.Now()); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, body)
}
