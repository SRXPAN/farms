package server

import (
	"net/http"
	"time"

	"farms/docs"
	"farms/internal/devices"
)

func (s *Server) onboardingRoutes() {
	s.mux.HandleFunc("GET /docs/NEW_PHONE_RUNBOOK.md", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write(docs.PhoneRunbook)
	})
	s.mux.HandleFunc("GET /api/devices/apks", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, devices.LocalAPKs(s.opts.Root))
	})
	for _, path := range []string{"GET /api/devices/{id}/onboarding", "POST /api/devices/{id}/provision",
		"POST /api/devices/{id}/confirm-login", "POST /api/devices/{id}/warmup-now", "PUT /api/devices/{id}/warmup-target"} {
		s.mux.HandleFunc(path, s.phoneStep)
	}
	s.mux.HandleFunc("PUT /api/feeds/{id}/autopilot", s.autoToggle)
	s.mux.HandleFunc("GET /api/brands/{id}/qc-retry", s.autoToggle)
	s.mux.HandleFunc("PUT /api/brands/{id}/qc-retry", s.autoToggle)
}

func (s *Server) phoneStep(w http.ResponseWriter, r *http.Request) {
	ctx, id := r.Context(), r.PathValue("id")
	store := s.opts.Store
	dev, err := store.GetDevice(ctx, id)
	if err != nil || dev.ID != id {
		http.Error(w, "пристрій не знайдено", 404)
		return
	}
	var p struct {
		Region   string `json:"region"`
		ProxyKey string `json:"proxy_env_key"`
		Days     int    `json:"warmup_target_days"`
	}
	svc := s.deviceService()
	switch r.Pattern {
	case "POST /api/devices/{id}/provision":
		if err = decodeJSON(r, &p); err == nil {
			err = svc.Provision(ctx, id, p.Region, p.ProxyKey, s.refreshGateway)
		}
	case "POST /api/devices/{id}/confirm-login":
		err = store.ConfirmLogin(ctx, id, time.Now())
	case "POST /api/devices/{id}/warmup-now":
		err = svc.Warmup(ctx, id)
	case "PUT /api/devices/{id}/warmup-target":
		if err = decodeJSON(r, &p); err == nil {
			err = store.SetWarmupTarget(ctx, id, p.Days, time.Now())
		}
	}
	if err != nil {
		writeErr(w, 400, err)
		return
	}
	o, err := store.Onboarding(ctx, id)
	if err != nil {
		writeErr(w, 500, err)
		return
	}
	writeJSON(w, 200, map[string]any{"device": o, "profile_available": devices.ModelProfile(s.opts.Root, dev.Model) != ""})
}

func (s *Server) autoToggle(w http.ResponseWriter, r *http.Request) {
	var p struct {
		Enabled *bool `json:"enabled"`
	}
	ctx, id := r.Context(), r.PathValue("id")
	var err error
	var enabled bool
	if r.Method == http.MethodGet {
		enabled, err = s.opts.Store.QCAutoRetry(ctx, id)
	} else {
		if decodeJSON(r, &p) != nil || p.Enabled == nil {
			http.Error(w, "очікується enabled", 400)
			return
		}
		enabled = *p.Enabled
		if r.Pattern == "PUT /api/feeds/{id}/autopilot" {
			err = s.opts.Store.SetFeedAutopilot(ctx, id, enabled, time.Now())
		} else {
			err = s.opts.Store.SetQCAutoRetry(ctx, id, enabled, time.Now())
		}
	}
	if err != nil {
		writeErr(w, 400, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"enabled": enabled})
}
