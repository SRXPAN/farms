package server

import (
	"context"
	"crypto/subtle"
	"errors"
	"net"
	"net/http"
	"time"

	"farms/internal/scheduler"
)

// MinShutdownToken keeps a guessable token from enabling remote stop: the desktop shell sends 64 hex chars.
const MinShutdownToken = 32

type healthResponse struct {
	OK        bool             `json:"ok"`
	Version   string           `json:"version"`
	Release   string           `json:"release,omitempty"` // the installed version, the update asks for it
	Commit    string           `json:"commit,omitempty"`
	Root      string           `json:"root"`
	Port      int              `json:"port"`
	Migration string           `json:"db_migration"`
	Scheduler scheduler.Status `json:"scheduler"`
}

func (s *Server) healthRoutes() {
	s.mux.HandleFunc("GET /api/health", s.handleHealth)
	s.mux.HandleFunc("POST /api/system/shutdown", s.handleShutdown)
}

// handleHealth is the readiness probe: it answers only once SQLite is migrated and readable,
// without loading .env, so the desktop shell can poll it every few hundred milliseconds.
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	migration, err := s.opts.Store.LatestMigration(ctx)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "error": "база даних недоступна"})
		return
	}
	resp := healthResponse{OK: true, Version: s.opts.Version, Release: s.updates.Installed(), Commit: Build().Commit, Root: s.opts.Root,
		Migration: migration, Scheduler: s.loop.Status()}
	if addr, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr); ok {
		if tcp, ok := addr.(*net.TCPAddr); ok {
			resp.Port = tcp.Port
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// handleShutdown stops Serve like Ctrl+C. It exists only when the launcher passed a one-time
// token through the environment; the guard has already required X-Factory-UI and a loopback Host.
func (s *Server) handleShutdown(w http.ResponseWriter, r *http.Request) {
	want := s.opts.ShutdownToken
	if len(want) < MinShutdownToken {
		http.NotFound(w, r)
		return
	}
	got := r.Header.Get("X-Factory-Token")
	if subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
		writeErr(w, http.StatusForbidden, errors.New("недійсний токен зупинки"))
		return
	}
	s.feed.add("info", "Зупинка за запитом настільної програми")
	writeJSON(w, http.StatusAccepted, map[string]bool{"ok": true})
	_ = http.NewResponseController(w).Flush()
	s.requestStop()
}

func (s *Server) setStop(cancel context.CancelFunc) {
	s.stopMu.Lock()
	defer s.stopMu.Unlock()
	s.stop = cancel
}

func (s *Server) requestStop() {
	s.stopMu.Lock()
	defer s.stopMu.Unlock()
	if s.stop != nil {
		s.stop()
	}
}
