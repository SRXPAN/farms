package server

import (
	"errors"
	"net/http"
	"time"

	"farms/internal/db"
	"farms/internal/models"
)

func (s *Server) economyRoutes() {
	s.mux.HandleFunc("GET /api/economics", s.economics)
	s.mux.HandleFunc("PUT /api/accounts/{id}/costs", s.costs)
	s.mux.HandleFunc("POST /api/accounts/{id}/payouts", s.payouts)
	s.mux.HandleFunc("POST /api/usage/settle", s.settle)
	s.mux.HandleFunc("POST /api/publications/{id}/observation", s.observation)
}

func (s *Server) economics(w http.ResponseWriter, r *http.Request) {
	month := r.URL.Query().Get("month")
	if month != "" {
		t, err := time.Parse("2006-01", month)
		if err != nil || t.Year() < 2020 || t.After(time.Now()) {
			invalid(w)
			return
		}
	}
	data, err := s.opts.Store.Economics(r.Context(), month, time.Now())
	if err != nil {
		writeErr(w, 500, errors.New("не вдалося завантажити звіт"))
		return
	}
	writeJSON(w, 200, data)
}

func (s *Server) costs(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Month string `json:"month"`
		Proxy *int64 `json:"proxy_cents"`
		Fixed *int64 `json:"fixed_cents"`
	}
	if decodeJSON(r, &b) != nil || b.Proxy == nil || b.Fixed == nil || s.opts.Store.SetRate(r.Context(), r.PathValue("id"), b.Month, *b.Proxy, *b.Fixed) != nil {
		invalid(w)
		return
	}
	writeJSON(w, 200, b)
}

func (s *Server) payouts(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Month string `json:"month"`
		Ref   string `json:"reference"`
		Cents int64  `json:"cents"`
	}
	if decodeJSON(r, &b) != nil || s.opts.Store.BookRevenue(r.Context(), r.PathValue("id"), b.Month, b.Ref, b.Cents) != nil {
		invalid(w)
		return
	}
	writeJSON(w, 200, map[string]bool{"saved": true})
}

func (s *Server) settle(w http.ResponseWriter, r *http.Request) {
	var b struct {
		ID    int64  `json:"id"`
		Micro *int64 `json:"micro"`
	}
	if decodeJSON(r, &b) != nil || b.Micro == nil || s.opts.Store.SettleUsage(r.Context(), b.ID, *b.Micro) != nil {
		invalid(w)
		return
	}
	writeJSON(w, 200, b)
}

func (s *Server) observation(w http.ResponseWriter, r *http.Request) {
	var b struct {
		db.Metric
		Observed string `json:"observed_at"`
	}
	id := r.PathValue("id")
	if !models.IsValidSafeID(id) || decodeJSON(r, &b) != nil {
		invalid(w)
		return
	}
	at, err := time.Parse(time.RFC3339, b.Observed)
	if err != nil || s.opts.Store.ImportMetric(r.Context(), id, b.Metric, at) != nil {
		invalid(w)
		return
	}
	writeJSON(w, 200, map[string]bool{"saved": true})
}
