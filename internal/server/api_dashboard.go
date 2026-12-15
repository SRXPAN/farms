package server

import (
	"context"
	"errors"
	"net/http"
	"time"

	"farms/internal/config"
	"farms/internal/doctor"
	"farms/internal/events"
	"farms/internal/llm"
)

type infoResponse struct {
	BuildInfo
	Migration      string   `json:"db_migration"`
	Version        string   `json:"version"`
	Instance       string   `json:"workbench_instance,omitempty"`
	Root           string   `json:"root"`
	EnvPath        string   `json:"env_path"`
	ConfigErrors   []string `json:"config_errors"`
	LLMProvider    string   `json:"llm_provider"`
	LLMModel       string   `json:"llm_model"`
	LLMBaseURL     string   `json:"llm_base_url"`
	LLMLocal       bool     `json:"llm_local"`
	LLMKeySet      bool     `json:"llm_key_set"`
	RoutingMode    string   `json:"llm_routing_mode"`
	LocalBaseURL   string   `json:"local_llm_base_url"`
	LocalModel     string   `json:"local_llm_model"`
	HardwareDevice string   `json:"hardware_device"`
	FFMPEGEncoder  string   `json:"ffmpeg_encoder"`
	Providers      []string `json:"providers"`
}

// handleInfo reports the active configuration (never the API key itself).
func (s *Server) handleInfo(w http.ResponseWriter, r *http.Request) {
	resp := infoResponse{Version: s.opts.Version, Instance: s.opts.Instance, Root: s.opts.Root, EnvPath: s.opts.EnvPath, Providers: config.LLMProviders}
	resp.BuildInfo = Build()
	if err := s.opts.Store.Reader().QueryRowContext(r.Context(), "SELECT coalesce(max(version),'') FROM schema_migrations").Scan(&resp.Migration); err != nil {
		writeErr(w, 500, err)
		return
	}
	cfg, err := s.loadConfig()
	if err != nil {
		resp.ConfigErrors = []string{err.Error()}
		writeJSON(w, http.StatusOK, resp)
		return
	}
	for _, e := range cfg.Validate() {
		resp.ConfigErrors = append(resp.ConfigErrors, e.Error())
	}
	resp.LLMProvider, resp.LLMModel, resp.LLMBaseURL = cfg.LLMProvider, cfg.LLMModel, cfg.LLMBaseURL
	resp.LLMLocal, resp.LLMKeySet = cfg.LLMIsLocal(), cfg.LLMAPIKey != ""
	resp.RoutingMode = cfg.LLMRoutingMode
	if local, ok := cfg.LocalLLM(); ok {
		resp.LocalBaseURL, resp.LocalModel = local.BaseURL, local.Model
	}
	resp.HardwareDevice, resp.FFMPEGEncoder = cfg.HardwareDevice, cfg.FFMPEGEncoder
	writeJSON(w, http.StatusOK, resp)
}

// handleStatus returns entity status counters, problem jobs and the current UI run state.
func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	rep, err := s.opts.Store.GetStatusReport(r.Context(), s.opts.LockPath)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"report": rep, "run": s.run.snapshot()})
}

// handleDoctor runs the same checks as `factory doctor`.
func (s *Server) handleDoctor(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	checks := doctor.Run(ctx, doctor.DefaultDepsForRoot(s.opts.Root), s.opts.Root, s.opts.EnvPath)
	writeJSON(w, http.StatusOK, map[string]any{"checks": checks, "has_failures": doctor.HasFailures(checks)})
}

// handleLLMTest performs a live round-trip to one LLM endpoint ({"target":"primary"|"local"}; an
// empty body tests the primary one). Each side of a hybrid setup is tested without fallback.
func (s *Server) handleLLMTest(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Target string `json:"target"`
	}
	if r.ContentLength != 0 {
		if err := decodeJSON(r, &body); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
	}
	if body.Target != "" && body.Target != config.RolePrimary && body.Target != config.RoleLocal {
		writeErr(w, http.StatusBadRequest, errors.New("target має бути primary або local"))
		return
	}
	cfg, err := s.loadConfig()
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if errs := cfg.Validate(); len(errs) > 0 {
		writeErr(w, http.StatusBadRequest, errs[0])
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	client := llm.NewClient(cfg, nil, events.NewRedactor(cfg.SecretValues()...)).WithLedger(s.opts.Store)
	res, err := client.TestCompletion(ctx, body.Target)
	if err != nil {
		s.feed.add("error", "Тест LLM ["+res.Role+"] не пройдено: "+err.Error())
		writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": err.Error(), "result": res})
		return
	}
	s.feed.add("info", "Тест LLM ["+res.Role+"] OK: "+res.Provider+"/"+res.Model)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": res})
}
