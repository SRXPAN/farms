package server

import (
	"net/http"
	"time"

	"farms/internal/db"
	"farms/internal/monetize"
)

func (s *Server) policyRoutes() {
	s.mux.HandleFunc("PUT /api/brands/{id}/policy", s.handlePolicy)
	s.mux.HandleFunc("PUT /api/topics/{id}/policy", s.handlePolicy)
	s.mux.HandleFunc("GET /api/zero-touch", s.handleZeroTouch)
}

type brandView struct {
	db.Brand
	db.BrandPolicy
}

// handlePolicy replaces all three settings. Empty topic values inherit the brand.
func (s *Server) handlePolicy(w http.ResponseWriter, r *http.Request) {
	var p monetize.Policy
	if err := decodeJSON(r, &p); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	id := r.PathValue("id")
	var err error
	if r.Pattern == "PUT /api/brands/{id}/policy" {
		err = s.opts.Store.SetBrandPolicy(r.Context(), id, p, time.Now())
	} else {
		err = s.opts.Store.SetTopicPolicy(r.Context(), id, p)
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// withDefaults fills the settings a new brand form left empty.
func withDefaults(p monetize.Policy, autoApprove bool) monetize.Policy {
	if p.Preset == "" {
		p.Preset = monetize.Short40
	}
	if p.CTA == "" {
		p.CTA = monetize.CTARatio
	}
	if p.Approve == "" {
		p.Approve = monetize.ApproveManual
		if autoApprove {
			p.Approve = monetize.ApproveQC
		}
	}
	return p
}

type zeroTouch struct {
	Topics   int `json:"topics"`
	HandsOff int `json:"hands_off"`
	// NextDigest is empty while the bot or the quiet mode is off.
	NextDigest string `json:"next_digest"`
}

func (s *Server) handleZeroTouch(w http.ResponseWriter, r *http.Request) {
	var z zeroTouch
	var err error
	if z.Topics, z.HandsOff, err = s.opts.Store.ZeroTouch(r.Context()); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if s.bot != nil && s.digest.Settings.Quiet {
		next, err := s.digest.Next(r.Context())
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		z.NextDigest = db.FormatTime(next)
	}
	writeJSON(w, http.StatusOK, z)
}
