package server

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"farms/internal/config"
	"farms/internal/pipeline"
)

// runState tracks the single background job started from the UI (run, dry-run, scout, generate).
// Jobs are mutually exclusive here and, through data/factory.lock, with `factory run` in a terminal.
type runState struct {
	mu         sync.Mutex
	wg         sync.WaitGroup
	closing    bool
	cancel     context.CancelFunc
	running    bool
	kind       string
	dryRun     bool
	startedAt  string
	finishedAt string
	summary    *pipeline.RunSummary
	message    string
	lastErr    string
	stopped    bool // a person has pressed «Зупинити»
	blocked    error
}

type runSnapshot struct {
	Running    bool                 `json:"running"`
	Kind       string               `json:"kind"`
	DryRun     bool                 `json:"dry_run"`
	StartedAt  string               `json:"started_at"`
	FinishedAt string               `json:"finished_at"`
	Summary    *pipeline.RunSummary `json:"summary"`
	Message    string               `json:"message"`
	Error      string               `json:"error"`
	CanStop    bool                 `json:"can_stop"`
	Stopped    bool                 `json:"stopped"`
}

func (rs *runState) snapshot() runSnapshot {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return runSnapshot{rs.running, rs.kind, rs.dryRun, rs.startedAt, rs.finishedAt, rs.summary, rs.message, rs.lastErr,
		rs.running && !rs.stopped && stoppable(rs.kind), rs.stopped}
}

func (rs *runState) isRunning() bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.running
}

func (rs *runState) wait() { rs.wg.Wait() }

// Exclude late requests before Wait. A tab closing cannot interrupt a job, server shutdown can.
func (rs *runState) shutdown() {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.closing = true
	if rs.cancel != nil {
		rs.cancel()
	}
}

// jobFunc returns an optional pipeline summary and a one-line human result.
type jobFunc func(ctx context.Context) (*pipeline.RunSummary, string, error)

// startJob runs fn in the background as the single UI job. It is detached from the HTTP request:
// closing the browser tab must never kill a render or a download mid-way.
func (s *Server) startJob(kind string, dryRun bool, fn jobFunc) (runSnapshot, error) {
	if s.setup != nil && s.setup.manager != nil && s.setup.manager.Status().Running {
		return runSnapshot{}, errors.New("триває встановлення компонентів — дочекайтеся завершення")
	}
	rs := s.run
	rs.mu.Lock()
	if rs.closing {
		rs.mu.Unlock()
		return runSnapshot{}, fmt.Errorf("сервер зупиняється")
	}
	if rs.blocked != nil {
		defer rs.mu.Unlock()
		return runSnapshot{}, rs.blocked
	}
	if rs.running {
		busy := rs.kind
		rs.mu.Unlock()
		return runSnapshot{}, fmt.Errorf("уже виконується задача «%s» — дочекайтеся завершення", busy)
	}
	rs.running, rs.kind, rs.dryRun = true, kind, dryRun
	rs.summary, rs.message, rs.lastErr, rs.stopped = nil, "", "", false
	rs.startedAt, rs.finishedAt = time.Now().UTC().Format(time.RFC3339Nano), ""
	rs.wg.Add(1)
	ctx, cancel := context.WithCancel(context.Background())
	rs.cancel = cancel
	rs.mu.Unlock()

	s.feed.add("info", kind+" запущено")
	go func() {
		defer rs.wg.Done()
		defer cancel()
		sum, msg, err := fn(ctx)
		if err != nil && rs.isStopped() {
			sum, msg, err = nil, "Зупинено, зроблене збережено", s.settleStopped()
		}
		rs.mu.Lock()
		rs.cancel = nil
		rs.running, rs.summary, rs.message = false, sum, msg
		rs.finishedAt = time.Now().UTC().Format(time.RFC3339)
		if err != nil {
			rs.lastErr = err.Error()
		}
		rs.mu.Unlock()
		switch {
		case err != nil:
			s.feed.add("error", kind+" завершився з помилкою: "+err.Error())
		case msg != "":
			s.feed.add("info", kind+": "+msg)
		}
		if sum != nil {
			for _, w := range sum.Warnings {
				s.feed.add("warn", w)
			}
		}
	}()
	return rs.snapshot(), nil
}

// runMessage is the one-line result of a pipeline pass.
func runMessage(sum pipeline.RunSummary) string {
	return fmt.Sprintf("sources=%d, clips=%d, rendered=%d, exported=%d, failed_exports=%d",
		sum.SourcesProcessed, sum.ClipsReady, sum.VariantsRendered, sum.PublicationsExported, sum.PublicationsFailed)
}

// passOptions loads .env and builds the pipeline options for a locked job.
func (s *Server) passOptions(requireValid bool, dryRun bool) (pipeline.PassOptions, error) {
	cfg, err := s.loadConfig()
	if err != nil {
		return pipeline.PassOptions{}, err
	}
	if errs := cfg.Validate(); len(errs) > 0 && requireValid {
		if !connected(cfg, "llm") && cfg.VaultError() == nil {
			return pipeline.PassOptions{}, errors.New("модель тексту не підключено")
		}
		return pipeline.PassOptions{}, fmt.Errorf("налаштування потребують уваги: %w", inWords(errs[0]))
	}
	return s.optionsWith(cfg, dryRun), nil
}

func (s *Server) optionsWith(cfg config.Config, dryRun bool) pipeline.PassOptions {
	return pipeline.PassOptions{Bot: s.bot, Root: s.opts.Root, Config: cfg, Store: s.opts.Store, LockPath: s.opts.LockPath,
		DryRun: dryRun, Logger: s.opts.Logger}
}

// optionsFor does not ask for a text model when the words of the video belong to its author.
func (s *Server) optionsFor(script string) (pipeline.PassOptions, error) {
	if !pipeline.IsOwnText(script) {
		return s.passOptions(true, false)
	}
	cfg, err := s.loadConfig()
	if err != nil {
		return pipeline.PassOptions{}, err
	}
	if errs := cfg.ValidateLocal(); len(errs) > 0 {
		return pipeline.PassOptions{}, fmt.Errorf("налаштування потребують уваги: %w", inWords(errs[0]))
	}
	return s.optionsWith(cfg, false), nil
}
