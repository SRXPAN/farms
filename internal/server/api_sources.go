package server

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"strconv"
	"time"

	"farms/internal/analytics"
	"farms/internal/db"
	"farms/internal/feeds"
	"farms/internal/pipeline"
)

// maxStudioImports bounds the list of the studio. Its counters always cover every import.
const maxStudioImports = 300

func (s *Server) sourceRoutes() {
	s.mux.HandleFunc("GET /api/sources/summary", s.handleSourcesSummary)
	s.mux.HandleFunc("POST /api/sources/refresh", s.handleSourcesRefresh)
	s.mux.HandleFunc("POST /api/sources/retry-failed", s.handleSourcesRetryFailed)
	s.mux.HandleFunc("POST /api/sources/clear-failed", s.handleSourcesClearFailed)
}

func (s *Server) handleSourcesSummary(w http.ResponseWriter, r *http.Request) {
	list, err := s.opts.Store.ListImports(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, db.SummarizeSources(list))
}

// sourceSettings fills the values a brand never chose with the ones in force, so the studio shows
// what really happens: the shortest interval of its feeds and donors and the limit of .env.
func (s *Server) sourceSettings(ctx context.Context, brandID string, all []db.BrandFeed, envLimit int) (db.SourceSettings, error) {
	out, err := s.opts.Store.GetSourceSettings(ctx, brandID)
	if err != nil {
		return out, err
	}
	if out.MaxDonorMin == nil {
		out.MaxDonorMin = &envLimit
	}
	if out.PollEveryMin != nil {
		return out, nil
	}
	every := 0
	shorter := func(brand string, minutes int) {
		if brand == brandID && (every == 0 || minutes < every) {
			every = minutes
		}
	}
	for _, f := range all {
		shorter(f.BrandID, f.PollIntervalMin)
	}
	channels, err := s.opts.Store.Channels(ctx)
	if err != nil {
		return out, err
	}
	for _, c := range channels {
		shorter(c.Brand, c.Minutes)
	}
	if every == 0 {
		every = 180 // what a new feed or donor gets
	}
	out.PollEveryMin = &every
	return out, nil
}

// handleSourcesRefresh is «Оновити джерела»: it checks every active feed and donor now, then runs
// the imports whose retry is overdue and the new donor videos that are processed automatically.
func (s *Server) handleSourcesRefresh(w http.ResponseWriter, r *http.Request) {
	if !emptyObject(r) {
		invalid(w)
		return
	}
	opts, err := s.passOptions(true, false)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	snap, err := s.startJob("Джерела", false, func(ctx context.Context) (*pipeline.RunSummary, string, error) {
		return s.refreshSources(ctx, opts)
	})
	respondJob(w, snap, err)
}

func (s *Server) refreshSources(ctx context.Context, o pipeline.PassOptions) (*pipeline.RunSummary, string, error) {
	store, problems := s.opts.Store, []error{}
	rep, err := (&feeds.Poller{Extract: s.articleExtractor(), PerFeed: true}).PollAll(ctx, store, true, true)
	if err != nil {
		return nil, "", err
	}
	if len(rep.Errors) > 0 {
		problems = append(problems, fmt.Errorf("не відповіли стрічки: %d", len(rep.Errors)))
	}
	c := analytics.Collector{Root: o.Root, Lock: o.LockPath, Store: store, Config: o.Config, Bot: o.Bot}
	if err := c.PollNow(ctx); err != nil {
		problems = append(problems, errors.New("не всі донорські канали перевірено"))
	}
	now := time.Now()
	due, err := store.OverdueSources(ctx, now)
	if err != nil {
		return nil, "", err
	}
	overdue := len(due)
	fresh, err := store.SubscribedWork(ctx, now)
	if err != nil {
		return nil, "", err
	}
	maps.Copy(due, fresh)
	o.NoPlan = true // the button is about sources, not about posts
	sum, err := pipeline.RunSources(ctx, o, due)
	if err != nil {
		problems = append(problems, err)
	}
	return &sum, fmt.Sprintf("нових ідей %d, повторено %d", rep.Added, overdue), errors.Join(problems...)
}

// sourceIDs reads the IDs the UI shows; bulk actions never reach rows outside the list.
func sourceIDs(r *http.Request) (ids []string, run bool, err error) {
	var body struct {
		IDs []string `json:"ids"`
		Run bool     `json:"run"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return nil, false, err
	}
	if len(body.IDs) > 1000 {
		return nil, false, errors.New("забагато відео за раз")
	}
	return body.IDs, body.Run, nil
}

// handleSourcesRetryFailed returns failed imports to the queue. With run=true the queue starts at
// once. A busy farm keeps the videos queued and says so with started=false.
func (s *Server) handleSourcesRetryFailed(w http.ResponseWriter, r *http.Request) {
	ids, run, err := sourceIDs(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	n, err := s.opts.Store.RetryFailedSources(r.Context(), ids, time.Now())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	s.feed.add("info", "Повернуто в чергу збійних відео: "+strconv.FormatInt(n, 10))
	reply := map[string]any{"retried": n, "started": false}
	if run && n > 0 {
		if opts, err := s.passOptions(true, false); err == nil {
			opts.NoPlan, opts.Sources = true, map[string]bool{}
			for _, id := range ids {
				opts.Sources[id] = true
			}
			snap, err := s.startJob("Run", false, func(ctx context.Context) (*pipeline.RunSummary, string, error) {
				sum, rErr := pipeline.RunPass(ctx, opts)
				return &sum, runMessage(sum), rErr
			})
			if err == nil {
				reply["started"], reply["run"] = true, snap
			}
		}
	}
	writeJSON(w, http.StatusOK, reply)
}

func (s *Server) handleSourcesClearFailed(w http.ResponseWriter, r *http.Request) {
	ids, _, err := sourceIDs(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	n, err := s.opts.Store.DeleteFailedSources(r.Context(), ids)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	s.feed.add("info", "Прибрано збійних відео: "+strconv.FormatInt(n, 10))
	writeJSON(w, http.StatusOK, map[string]int64{"deleted": n})
}
