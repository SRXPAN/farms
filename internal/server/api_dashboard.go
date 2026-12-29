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
	ConfigErrors   []string `json:"config_errors"`
	LLMProvider    string   `json:"llm_provider"`
	LLMModel       string   `json:"llm_model"`
	LLMBaseURL     string   `json:"llm_base_url"`
	LLMLocal       bool     `json:"llm_local"`
	LLMKeySet      bool     `json:"llm_key_set"`
	ModelOff       bool     `json:"model_off"` // no text model is connected: a choice, not a broken setting
	RoutingMode    string   `json:"llm_routing_mode"`
	LocalBaseURL   string   `json:"local_llm_base_url"`
	LocalModel     string   `json:"local_llm_model"`
	HardwareDevice string   `json:"hardware_device"`
	FFMPEGEncoder  string   `json:"ffmpeg_encoder"`
	Voice          string   `json:"tts_provider"`
	Providers      []string `json:"providers"`
	Absent         []string `json:"absent"` // ways of work this copy of the program does not have
}

// handleInfo reports the active configuration (never the API key itself).
func (s *Server) handleInfo(w http.ResponseWriter, r *http.Request) {
	resp := infoResponse{Version: s.opts.Version, Instance: s.opts.Instance, Root: s.opts.Root, Providers: config.LLMProviders, Absent: s.absent()}
	resp.BuildInfo = Build()
	migration, err := s.opts.Store.LatestMigration(r.Context())
	if err != nil {
		writeErr(w, 500, err)
		return
	}
	resp.Migration = migration
	cfg, err := s.loadConfig()
	if err != nil {
		resp.ConfigErrors = []string{err.Error()}
		writeJSON(w, http.StatusOK, resp)
		return
	}
	validate := cfg.Validate
	if resp.ModelOff = !connected(cfg, "llm") && cfg.VaultError() == nil; resp.ModelOff {
		validate = cfg.ValidateLocal
	}
	for _, e := range validate() {
		resp.ConfigErrors = append(resp.ConfigErrors, e.Error())
	}
	resp.LLMProvider, resp.LLMModel, resp.LLMBaseURL = cfg.LLMProvider, cfg.LLMModel, cfg.LLMBaseURL
	resp.LLMLocal, resp.LLMKeySet = cfg.LLMIsLocal(), cfg.LLMAPIKey != ""
	resp.RoutingMode = cfg.LLMRoutingMode
	if local, ok := cfg.LocalLLM(); ok {
		resp.LocalBaseURL, resp.LocalModel = local.BaseURL, local.Model
	}
	resp.HardwareDevice, resp.FFMPEGEncoder = cfg.HardwareDevice, cfg.FFMPEGEncoder
	resp.Voice = cfg.TTSProvider
	writeJSON(w, http.StatusOK, resp)
}

// handleDoctor runs the same checks as `factory doctor`.
func (s *Server) handleDoctor(w http.ResponseWriter, r *http.Request) {
	if name := r.URL.Query().Get("check"); name != "" {
		s.recheck(w, r, name)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	checks := doctor.Run(ctx, doctor.DefaultDepsForRoot(s.opts.Root), s.opts.Root, s.opts.EnvPath)
	checks = s.withConnections(r, checks)
	for i := range checks {
		checks[i].Detail = s.withoutRoot(checks[i].Detail)
	}
	writeJSON(w, http.StatusOK, map[string]any{"checks": checks, "has_failures": doctor.HasFailures(checks),
		"env_hints": configurableIntegrationKeys, "tts": voiceMatrix(checks)})
}

// handleLLMTest performs a live round-trip to one LLM endpoint ({"target":"primary"|"local"}; an
// empty body tests the primary one). Each side of a hybrid setup is tested without fallback.
func (s *Server) handleLLMTest(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Target  string `json:"target"`
		Confirm bool   `json:"confirm"` // the owner has seen that this request is paid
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
	if ep := cfg.PrimaryLLM(); body.Target != config.RoleLocal && !ep.IsLocal() && !body.Confirm {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "проба моделі " + ep.Model + " може бути платною, спершу підтвердьте її", "paid": true})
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
