package server

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"farms/internal/db"
)

// supportState keeps the report a person has just read: exactly these bytes are saved, never a newer version.
type supportState struct {
	mu         sync.Mutex
	name, text string
	saved      string
}

func (s *Server) supportRoutes() {
	s.mux.HandleFunc("GET /api/support", s.handleSupport)
	s.mux.HandleFunc("POST /api/support/package", s.handleSupportPackage)
	s.mux.HandleFunc("POST /api/support/package/save", s.handleSupportSave)
	s.mux.HandleFunc("POST /api/support/package/show", s.handleSupportShow)
}

func (s *Server) handleSupport(w http.ResponseWriter, r *http.Request) {
	costs, err := s.opts.Store.CostHistory(r.Context(), 60)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, errors.New("не вдалося прочитати історію витрат"))
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Costs []db.CostRow `json:"costs"`
	}{costs})
}

// handleSupportPackage only shows the report. Nothing is written and nothing is sent anywhere.
func (s *Server) handleSupportPackage(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	now := time.Now()
	text, err := s.supportPackage(ctx, now)
	if err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	s.support.mu.Lock()
	s.support.name, s.support.text, s.support.saved = "Frankenstein-діагностика-"+now.Format("2006-01-02-150405")+".txt", text, ""
	name := s.support.name
	s.support.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"name": name, "text": text, "sha256": fmt.Sprintf("%x", sha256.Sum256([]byte(text)))})
}

func supportFolder() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Documents", "Frankenstein")
}

// handleSupportSave writes the report that was shown. The page names it by its hash, so it cannot save another one.
func (s *Server) handleSupportSave(w http.ResponseWriter, r *http.Request) {
	var body struct {
		SHA string `json:"sha256"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.support.mu.Lock()
	defer s.support.mu.Unlock()
	if s.support.text == "" || body.SHA != fmt.Sprintf("%x", sha256.Sum256([]byte(s.support.text))) {
		writeErr(w, http.StatusConflict, errors.New("спершу перегляньте пакет ще раз"))
		return
	}
	folder := supportFolder()
	target := filepath.Join(folder, s.support.name)
	err := os.MkdirAll(folder, 0o755)
	if folder == "" {
		err = errors.New("немає папки користувача")
	}
	if err == nil {
		err = os.WriteFile(target+".part", []byte(s.support.text), 0o600)
	}
	if err == nil {
		err = os.Rename(target+".part", target)
	}
	if err != nil {
		_ = os.Remove(target + ".part")
		writeErr(w, http.StatusConflict, fmt.Errorf("файл не збережено, перевірте місце на диску й папку «Документи»: %w", err))
		return
	}
	s.support.saved = target
	writeJSON(w, http.StatusOK, map[string]string{"saved": target})
}

func (s *Server) handleSupportShow(w http.ResponseWriter, _ *http.Request) {
	s.support.mu.Lock()
	saved := s.support.saved
	s.support.mu.Unlock()
	if _, err := os.Stat(saved); saved == "" || err != nil {
		writeErr(w, http.StatusNotFound, errors.New("файла вже немає на цьому місці, збережіть його ще раз"))
		return
	}
	s.desk.reveal(saved)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
