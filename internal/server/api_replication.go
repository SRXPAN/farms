package server

import (
	"database/sql"
	"errors"
	"net/http"
	"time"

	"farms/internal/db"
	"farms/internal/models"
)

func (s *Server) replicationRoutes() {
	s.mux.HandleFunc("GET /api/replication/rules", s.handleReplicationRules)
	s.mux.HandleFunc("POST /api/replication/rules", s.handleReplicationRuleSave)
	s.mux.HandleFunc("DELETE /api/replication/rules/{id}", s.handleReplicationRuleDelete)
}

func (s *Server) handleReplicationRules(w http.ResponseWriter, r *http.Request) {
	rules, err := s.opts.Store.ListReplicationRules(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rules": rules})
}

// handleReplicationRuleSave creates the rule of a brand pair or replaces it: one pair, one rule.
func (s *Server) handleReplicationRuleSave(w http.ResponseWriter, r *http.Request) {
	var body struct {
		SourceBrandID string `json:"source_brand_id"`
		TargetBrandID string `json:"target_brand_id"`
		MinViews24h   int64  `json:"min_views_24h"`
		MinViews48h   int64  `json:"min_views_48h"`
		Enabled       bool   `json:"enabled"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	rule, err := s.opts.Store.SaveReplicationRule(r.Context(), db.ReplicationRule{SourceBrandID: body.SourceBrandID, TargetBrandID: body.TargetBrandID,
		MinViews24h: body.MinViews24h, MinViews48h: body.MinViews48h, Enabled: body.Enabled}, time.Now())
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.feed.add("info", "Правило реплікації збережено: "+rule.ID)
	writeJSON(w, http.StatusOK, rule)
}

func (s *Server) handleReplicationRuleDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !models.IsValidSafeID(id) {
		writeErr(w, http.StatusBadRequest, errors.New("некоректний ідентифікатор правила"))
		return
	}
	err := s.opts.Store.DeleteReplicationRule(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		writeErr(w, http.StatusNotFound, errors.New("правило не знайдено"))
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	s.feed.add("info", "Правило реплікації видалено: "+id)
	writeJSON(w, http.StatusOK, map[string]string{"id": id})
}
