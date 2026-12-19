package server

import (
	"errors"
	"net/http"
	"sync"
	"time"

	"farms/internal/db"
	"farms/internal/diskguard"
)

// A disk walk is requested by the System tab, never by the live canvas poll.
type storageCache struct {
	mu    sync.Mutex
	at    time.Time
	usage diskguard.Usage
}

func (s *Server) storageUsage(w http.ResponseWriter, r *http.Request) {
	c := &s.storage
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Since(c.at) >= 30*time.Second {
		usage, err := diskguard.Measure(r.Context(), s.opts.Root)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, errors.New("не вдалося виміряти робочі папки"))
			return
		}
		c.at, c.usage = time.Now(), usage
	}
	writeJSON(w, http.StatusOK, map[string]any{"bytes": c.usage, "measured_at": db.FormatTime(c.at)})
}

func (s *Server) invalidateStorage() {
	s.storage.mu.Lock()
	s.storage.at = time.Time{}
	s.storage.mu.Unlock()
}

func (s *Server) clearCache(w http.ResponseWriter, r *http.Request) {
	result, err := diskguard.ClearCache(r.Context(), s.opts.Store, s.opts.Root, s.opts.LockPath)
	s.invalidateStorage()
	if err != nil {
		if errors.Is(err, db.ErrDaemonAlreadyRunning) {
			writeErr(w, http.StatusConflict, errors.New("ферма працює, повторіть після завершення задач"))
		} else {
			writeErr(w, http.StatusInternalServerError, errors.New("не вдалося очистити кеш"))
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"files": result.Files, "bytes": result.Bytes})
}
