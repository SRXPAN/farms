package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"farms/internal/pipeline"
)

// runState tracks the single background pipeline pass started from the UI.
type runState struct {
	mu         sync.Mutex
	wg         sync.WaitGroup
	running    bool
	dryRun     bool
	startedAt  string
	finishedAt string
	summary    *pipeline.RunSummary
	lastErr    string
}

type runSnapshot struct {
	Running    bool                 `json:"running"`
	DryRun     bool                 `json:"dry_run"`
	StartedAt  string               `json:"started_at"`
	FinishedAt string               `json:"finished_at"`
	Summary    *pipeline.RunSummary `json:"summary"`
	Error      string               `json:"error"`
}

func (rs *runState) snapshot() runSnapshot {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return runSnapshot{rs.running, rs.dryRun, rs.startedAt, rs.finishedAt, rs.summary, rs.lastErr}
}

func (rs *runState) isRunning() bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.running
}

func (rs *runState) wait() { rs.wg.Wait() }

func (s *Server) handleSources(w http.ResponseWriter, r *http.Request) {
	list, err := s.opts.Store.ListSources(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, nonNil(list))
}

// handleSourceAdd mirrors `factory source add <url>`.
func (s *Server) handleSourceAdd(w http.ResponseWriter, r *http.Request) {
	var body struct {
		URL string `json:"url"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	src, existed, err := s.opts.Store.AddOrGetSource(r.Context(), body.URL, time.Now())
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	msg := "Додано донора " + src.ID
	if existed {
		msg = "Донор уже є: " + src.ID + " (статус " + src.Status + ") — Re-fanout для нових брендів"
	}
	s.feed.add("info", msg)
	writeJSON(w, http.StatusOK, map[string]any{"existed": existed, "source": src})
}

func (s *Server) handleClips(w http.ResponseWriter, r *http.Request) {
	list, err := s.opts.Store.ListClipViews(r.Context(), 300)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, nonNil(list))
}

func (s *Server) handleVariants(w http.ResponseWriter, r *http.Request) {
	list, err := s.opts.Store.ListVariantViews(r.Context(), 300)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, nonNil(list))
}

func (s *Server) handleRunState(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.run.snapshot())
}

// handleRunStart launches one pipeline pass ({"dry_run": bool}) in the background. The pass takes
// data/factory.lock, so a concurrent `factory run` in a terminal is rejected instead of racing.
func (s *Server) handleRunStart(w http.ResponseWriter, r *http.Request) {
	var body struct {
		DryRun bool `json:"dry_run"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	cfg, err := s.loadConfig()
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if errs := cfg.Validate(); len(errs) > 0 && !body.DryRun {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("невалідний .env: %w", errs[0]))
		return
	}

	rs := s.run
	rs.mu.Lock()
	if rs.running {
		rs.mu.Unlock()
		writeErr(w, http.StatusConflict, errors.New("прогін уже виконується"))
		return
	}
	rs.running, rs.dryRun, rs.lastErr, rs.summary = true, body.DryRun, "", nil
	rs.startedAt, rs.finishedAt = time.Now().UTC().Format(time.RFC3339), ""
	rs.wg.Add(1)
	rs.mu.Unlock()

	mode := "Run"
	if body.DryRun {
		mode = "Dry-Run"
	}
	s.feed.add("info", mode+" запущено")
	go func() {
		defer rs.wg.Done()
		// Detached from the HTTP request: closing the tab must not kill a render mid-way.
		sum, runErr := pipeline.RunPass(context.Background(), pipeline.PassOptions{
			Root: s.opts.Root, Config: cfg, Store: s.opts.Store, LockPath: s.opts.LockPath,
			DryRun: body.DryRun, Logger: s.opts.Logger,
		})
		rs.mu.Lock()
		rs.running, rs.summary = false, &sum
		rs.finishedAt = time.Now().UTC().Format(time.RFC3339)
		if runErr != nil {
			rs.lastErr = runErr.Error()
		}
		rs.mu.Unlock()
		s.reportRun(mode, sum, runErr)
	}()
	writeJSON(w, http.StatusAccepted, s.run.snapshot())
}

func (s *Server) reportRun(mode string, sum pipeline.RunSummary, err error) {
	if err != nil {
		s.feed.add("error", mode+" завершився з помилкою: "+err.Error())
		return
	}
	s.feed.add("info", fmt.Sprintf("%s завершено: sources=%d, clips=%d, rendered=%d, exported=%d, failed_exports=%d",
		mode, sum.SourcesProcessed, sum.ClipsReady, sum.VariantsRendered, sum.PublicationsExported, sum.PublicationsFailed))
	for _, warn := range sum.Warnings {
		s.feed.add("warn", warn)
	}
}

// handleRetry mirrors `factory retry [--force-reupload] <entity> <id>`.
func (s *Server) handleRetry(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Entity string `json:"entity"`
		ID     string `json:"id"`
		Force  bool   `json:"force"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	status, err := s.opts.Store.ManualRetry(r.Context(), strings.TrimSpace(body.Entity), strings.TrimSpace(body.ID), body.Force, time.Now())
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.feed.add("info", fmt.Sprintf("Retry %s/%s -> %s", body.Entity, body.ID, status))
	writeJSON(w, http.StatusOK, map[string]string{"status": status})
}
