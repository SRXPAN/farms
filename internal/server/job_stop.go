package server

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"farms/internal/pipeline"
)

// Only work that begins again from a finished part can be stopped by a person. A publication never is: after an
// interrupted upload nobody knows whether the post is online.
var stopKinds = []string{"Кадрівка ", "Перевірка ", "Scout "}

func stoppable(kind string) bool {
	for _, k := range stopKinds {
		if strings.HasPrefix(kind, k) {
			return true
		}
	}
	return false
}

func (rs *runState) isStopped() bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.stopped
}

var errNothingToStop = errors.New("цю роботу не можна зупинити, вона скоро завершиться сама")

func (rs *runState) stop() error {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if !rs.running {
		return errors.New("зараз нічого не виконується")
	}
	if !stoppable(rs.kind) || rs.cancel == nil {
		return errNothingToStop
	}
	rs.stopped = true
	rs.cancel()
	return nil
}

// settleStopped returns the interrupted video to its last finished part, so it is not shown as working for ever.
func (s *Server) settleStopped() error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cfg, err := s.loadConfig()
	if err != nil {
		return err
	}
	return pipeline.Settle(ctx, s.optionsWith(cfg, false))
}

func (s *Server) handleRunStop(w http.ResponseWriter, _ *http.Request) {
	if err := s.run.stop(); err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusAccepted, s.run.snapshot())
}
