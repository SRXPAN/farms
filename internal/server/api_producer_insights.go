package server

import (
	"errors"
	"net/http"
	"time"

	"farms/internal/db"
	"farms/internal/models"
)

func (s *Server) producerInsightsRoutes() {
	s.mux.HandleFunc("GET /api/producer-weekly", func(w http.ResponseWriter, r *http.Request) {
		var sub weeklyConsent
		var test testState
		cfg, err := s.loadConfig()
		if err != nil || !s.recall(r.Context(), weeklyKey, &sub) || !s.recall(r.Context(), telegramTest, &test) || sub.Recipient == "" || weeklyRecipient(cfg, test) != sub.Recipient {
			sub.Brand = ""
		}
		writeJSON(w, 200, map[string]string{"brand": sub.Brand})
	})
	s.mux.HandleFunc("GET /api/brands/{id}/producer-digest", s.producerDigest)
	s.mux.HandleFunc("PUT /api/brands/{id}/producer-digest", s.producerDigest)
	for _, action := range []string{"effect", "signals", "economy", "week"} {
		s.mux.HandleFunc("GET /api/brands/{id}/producer-"+action, s.producerInsights(action))
	}
	s.mux.HandleFunc("POST /api/brands/{id}/producer-effect", s.producerInsights("decision"))
	s.mux.HandleFunc("POST /api/brands/{id}/producer-week", s.producerInsights("pilot"))
}

func (s *Server) producerInsights(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		brand := r.PathValue("id")
		if !models.IsValidSafeID(brand) {
			invalid(w)
			return
		}
		ctx := r.Context()
		store := s.opts.Store
		now := time.Now()
		at := now
		var err error
		if raw := r.URL.Query().Get("at"); raw != "" {
			at, err = time.Parse(time.RFC3339, raw)
			if err != nil || at.After(now) {
				writeErr(w, 400, errors.New("Перевірте дату зрізу."))
				return
			}
		}
		var out any
		switch action {
		case "week":
			out, err = store.ProducerPilot(ctx, brand, at)
		case "pilot":
			var in db.PilotChange
			if err = decodeJSON(r, &in); err == nil {
				err = store.ChangePilot(ctx, brand, in, now)
			}
			if err == nil {
				out, err = store.ProducerPilot(ctx, brand, now)
			}
		case "signals":
			out, err = store.ProducerSignals(ctx, brand, now)
		case "economy":
			money, e := store.ProducerMoney(ctx, brand, r.URL.Query().Get("month"), r.URL.Query().Get("currency"), now)
			if e != nil {
				err = e
				break
			}
			svc, e := s.allocatorService()
			if e != nil {
				err = e
				break
			}
			plan, e := svc.Preview(ctx)
			if e != nil {
				err = e
				break
			}
			money.Compare(plan)
			out = money
		case "effect":
			out, err = store.LearningPreview(ctx, brand, r.URL.Query().Get("trial"), at, now)
		case "decision":
			var in struct {
				Trial    string `json:"trial"`
				Revision int    `json:"revision"`
				Action   string `json:"action"`
			}
			if err = decodeJSON(r, &in); err == nil {
				err = store.DecideLearning(ctx, brand, db.LearningDecision{Trial: in.Trial, Revision: in.Revision, Action: in.Action}, now)
			}
			out = map[string]bool{"ok": err == nil}
		}
		if err != nil {
			writeErr(w, 400, err)
			return
		}
		writeJSON(w, 200, out)
	}
}
