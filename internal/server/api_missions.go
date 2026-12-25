package server

import (
	"errors"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"farms/internal/db"
)

// Missions, priorities, client campaigns, the channel passport and ban recovery (0025).
// A channel here is a platform account; /api/channels/{id}/allocation and /test-proxy use the same ID.
func (s *Server) missionRoutes() {
	s.mux.HandleFunc("GET /api/missions", s.handleMissions)
	s.mux.HandleFunc("GET /api/missions/queue", s.handleMissionQueue)
	s.mux.HandleFunc("GET /api/channels/{id}/passport", s.handlePassport)
	s.mux.HandleFunc("PUT /api/channels/{id}/mission", s.handleMissionSet)
	s.mux.HandleFunc("POST /api/channels/{id}/campaign", s.handleCampaign)
	s.mux.HandleFunc("PATCH /api/channels/{id}/campaign", s.handleCampaign)
	s.mux.HandleFunc("DELETE /api/channels/{id}/campaign", s.handleCampaign)
	s.mux.HandleFunc("POST /api/channels/{id}/ban-recovery", s.handleBanRecovery)
	s.mux.HandleFunc("GET /api/proxies", s.handleProxies)
	s.mux.HandleFunc("PUT /api/proxies/{key}", s.handleProxyStatus)
}

type missionOption struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Priority int    `json:"default_priority"`
}

func missionOptions() []missionOption {
	out := []missionOption{}
	for _, m := range []string{db.MissionClientOrder, db.MissionOwnProduct, db.MissionGrowth, db.MissionWarmup} {
		out = append(out, missionOption{ID: m, Label: db.MissionLabel(m), Priority: db.DefaultPriority(m)})
	}
	return out
}

// configuredProxyKeys lists PROXY_… names that have a value; values are never read into the response.
func (s *Server) configuredProxyKeys() []string {
	seen := map[string]bool{}
	if c, err := s.loadConfig(); err == nil {
		for k, v := range c.Extras {
			if strings.HasPrefix(k, "PROXY_") && strings.TrimSpace(v) != "" {
				seen[k] = true
			}
		}
	}
	for _, kv := range os.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok && strings.HasPrefix(k, "PROXY_") && strings.TrimSpace(v) != "" {
			seen[k] = true
		}
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (s *Server) handleMissions(w http.ResponseWriter, r *http.Request) {
	channels, err := s.opts.Store.MissionSummaries(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	proxies, err := s.opts.Store.ListProxies(r.Context(), s.configuredProxyKeys())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"channels": channels, "proxies": proxies, "missions": missionOptions()})
}

func (s *Server) handleMissionQueue(w http.ResponseWriter, r *http.Request) {
	q, err := s.opts.Store.PriorityQueue(r.Context(), 30)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	events, err := s.opts.Store.ListChannelEvents(r.Context(), "", 15)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"queue": q, "events": events})
}

func (s *Server) handlePassport(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	p, err := s.opts.Store.ChannelPassport(r.Context(), id)
	if err != nil {
		writeErr(w, missionStatus(err), err)
		return
	}
	events, err := s.opts.Store.ListChannelEvents(r.Context(), id, 20)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	proxies, err := s.opts.Store.ListProxies(r.Context(), s.configuredProxyKeys())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"passport": p, "events": events, "proxies": proxies,
		"regions": db.ActiveRegions(), "missions": missionOptions()})
}

func (s *Server) handleMissionSet(w http.ResponseWriter, r *http.Request) {
	var in db.MissionInput
	if err := decodeJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	m, err := s.opts.Store.SetChannelMission(r.Context(), r.PathValue("id"), in, time.Now().UTC())
	if err != nil {
		writeErr(w, missionStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "mission": m})
}

func (s *Server) handleCampaign(w http.ResponseWriter, r *http.Request) {
	id, now := r.PathValue("id"), time.Now().UTC()
	var (
		c   db.Campaign
		err error
	)
	if r.Method == http.MethodDelete {
		c, err = s.opts.Store.EndCampaign(r.Context(), id, now)
	} else {
		var in db.CampaignInput
		if err = decodeJSON(r, &in); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		if r.Method == http.MethodPost {
			c, err = s.opts.Store.StartCampaign(r.Context(), id, in, now)
		} else {
			c, err = s.opts.Store.UpdateCampaign(r.Context(), id, in, now)
		}
	}
	if err != nil {
		writeErr(w, missionStatus(err), err)
		return
	}
	m, err := s.opts.Store.ChannelMission(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "campaign": c, "mission": m})
}

// handleBanRecovery marks a ban or applies the replacement. A replacement changes how the channel
// reaches the platform, so it waits for any running pass like the delivery settings do.
func (s *Server) handleBanRecovery(w http.ResponseWriter, r *http.Request) {
	var in db.BanRecovery
	if err := decodeJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	id, now := r.PathValue("id"), time.Now().UTC()
	var (
		res db.BanRecoveryResult
		err error
	)
	switch in.Action {
	case "mark_banned":
		res, err = s.opts.Store.MarkChannelBanned(r.Context(), id, in.Reason, now)
	case "recover":
		lock, lockErr := db.AcquireDaemonLock(s.opts.LockPath)
		if lockErr != nil {
			writeErr(w, http.StatusConflict, errors.New("ферма зараз виконує прохід: спробуйте за хвилину"))
			return
		}
		res, err = s.opts.Store.RecoverChannel(r.Context(), id, in, now)
		lock.Release()
	default:
		writeErr(w, http.StatusBadRequest, errors.New("action має бути mark_banned або recover"))
		return
	}
	if err != nil {
		writeErr(w, missionStatus(err), err)
		return
	}
	if in.Action == "recover" {
		s.feed.add("info", "Паспорт каналу оновлено: "+res.Passport.Platform+" @"+strings.TrimPrefix(res.Passport.Handle, "@"))
	} else {
		s.feed.add("warn", "Канал позначено як заблокований: "+res.Passport.Platform+" @"+strings.TrimPrefix(res.Passport.Handle, "@"))
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": res})
}

func (s *Server) handleProxies(w http.ResponseWriter, r *http.Request) {
	proxies, err := s.opts.Store.ListProxies(r.Context(), s.configuredProxyKeys())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, proxies)
}

func (s *Server) handleProxyStatus(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Status string `json:"status"`
		Reason string `json:"reason"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	key := r.PathValue("key")
	if err := s.opts.Store.SetProxyStatus(r.Context(), key, in.Status, in.Reason, time.Now().UTC()); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "env_key": key, "status": in.Status})
}

// missionStatus maps a missing channel to 404 and every validation message to 400.
func missionStatus(err error) int {
	if msg := err.Error(); strings.HasPrefix(msg, "канал ") && strings.HasSuffix(msg, "не знайдено") {
		return http.StatusNotFound
	}
	return http.StatusBadRequest
}
