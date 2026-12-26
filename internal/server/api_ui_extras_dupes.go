package server

import (
	"context"
	"net/http"
	"path/filepath"
	"sync"
	"time"

	"farms/internal/dupes"
	"farms/internal/toolchain"
)

const (
	dupesWait   = 6 * time.Second // one request never holds the browser longer than this
	dupesBudget = 10 * time.Minute
	dupesFresh  = 5 * time.Minute // a result nobody collected is replaced after this
)

// dupesJob runs one duplicate scan in the background. Requests start it, follow it and collect it.
type dupesJob struct {
	mu sync.Mutex
	dupesState
}

type dupesState struct {
	finished    chan struct{} // nil = nothing started or already collected
	started     time.Time
	ended       time.Time
	done, total int
	report      dupes.Report
	err         error
}

func (s *Server) handleDuplicatesReport(w http.ResponseWriter, r *http.Request) {
	tc := toolchain.Resolve(s.opts.Root)
	ff, _, err := tc.LookPath("ffmpeg")
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"total_checked": 0, "skipped": 0, "groups": []any{}, "method": "unavailable", "note": "FFmpeg не знайдено", "read_only": true,
		})
		return
	}
	ffprobe, _, _ := tc.LookPath("ffprobe")
	j := &s.dupes
	j.mu.Lock()
	if j.finished == nil || !j.ended.IsZero() && time.Since(j.ended) > dupesFresh {
		j.dupesState = dupesState{finished: make(chan struct{}), started: time.Now()}
		go s.scanDupes(ff, ffprobe, j.finished)
	}
	finished := j.finished
	j.mu.Unlock()

	wait := time.NewTimer(dupesWait)
	defer wait.Stop()
	select {
	case <-finished:
	case <-wait.C:
	case <-r.Context().Done():
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.ended.IsZero() {
		writeJSON(w, http.StatusOK, map[string]any{"running": true, "done": j.done, "total": j.total, "groups": []any{}, "read_only": true})
		return
	}
	j.finished = nil
	if j.err != nil {
		writeErr(w, http.StatusInternalServerError, j.err)
		return
	}
	groups := make([]dupes.Pair, len(j.report.Pairs))
	for i, p := range j.report.Pairs {
		p.A.Path, p.B.Path = filepath.Base(p.A.Path), filepath.Base(p.B.Path)
		groups[i] = p
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"running":       false,
		"total_checked": j.report.Checked,
		"skipped":       j.report.Skipped,
		"uniform":       j.report.Uniform,
		"pending":       j.report.Pending,
		"groups":        groups,
		"method":        j.report.Method,
		"duration_ms":   j.ended.Sub(j.started).Milliseconds(),
		"read_only":     true,
	})
}

// scanDupes outlives the request that started it, so a closed tab does not waste the work.
func (s *Server) scanDupes(ffmpeg, ffprobe string, finished chan struct{}) {
	ctx := context.Background()
	files, missing, err := dupes.Library(ctx, s.opts.Store, s.opts.Root)
	var rep dupes.Report
	if err == nil {
		s.dupes.progress(0, len(files))
		rep, err = dupes.Scan(ctx, files, dupes.Options{
			FFmpeg: ffmpeg, FFprobe: ffprobe, CacheDir: dupes.CacheDir(s.opts.Root),
			MinFrames: 8, Budget: dupesBudget, Progress: s.dupes.progress,
		})
		rep.Skipped += missing
	}
	s.dupes.mu.Lock()
	s.dupes.report, s.dupes.err, s.dupes.ended = rep, err, time.Now()
	s.dupes.mu.Unlock()
	close(finished)
}

func (j *dupesJob) progress(done, total int) {
	j.mu.Lock()
	j.done, j.total = done, total
	j.mu.Unlock()
}
