package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"

	"farms/internal/events"
)

// feedItem is a Workbench-level log line (run started/finished, warnings, UI actions).
type feedItem struct {
	Seq     int64  `json:"seq"`
	Level   string `json:"level"`
	Message string `json:"message"`
	At      string `json:"at"`
}

// feed is a bounded in-memory ring of feedItems shared by all SSE clients.
type feed struct {
	mu    sync.Mutex
	seq   int64
	max   int
	items []feedItem
}

func newFeed(max int) *feed { return &feed{max: max} }

func (f *feed) add(level, msg string) {
	msg = events.Shared(msg) // the stream of the window does not pass the JSON guard
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seq++
	f.items = append(f.items, feedItem{Seq: f.seq, Level: level, Message: msg, At: time.Now().UTC().Format(time.RFC3339)})
	if len(f.items) > f.max {
		f.items = f.items[len(f.items)-f.max:]
	}
}

// after returns items with Seq > seq and the newest sequence number.
func (f *feed) after(seq int64) ([]feedItem, int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []feedItem
	for _, it := range f.items {
		if it.Seq > seq {
			out = append(out, it)
		}
	}
	return out, f.seq
}

// handleEventStream is a Server-Sent Events stream of persisted pipeline_events (adapter progress)
// plus Workbench log lines. Pipeline events carry their DB id, so EventSource reconnects resume via
// the Last-Event-ID header without gaps.
func (s *Server) handleEventStream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Connection", "keep-alive")

	var lastEventID int64
	if v, err := strconv.ParseInt(r.Header.Get("Last-Event-ID"), 10, 64); err == nil {
		lastEventID = v
	}
	var lastSeq int64
	if lastEventID == 0 { // fresh tab: replay recent UI log too
		lastSeq = 0
	} else {
		_, lastSeq = s.feed.after(0)
	}

	ticker := time.NewTicker(time.Second)
	guard := s.jsonGuard(w)
	var script string
	defer ticker.Stop()
	for {
		evs, err := s.opts.Store.ListRecentEvents(r.Context(), lastEventID, 100)
		if err == nil {
			for _, ev := range evs {
				b, _ := json.Marshal(guard.clean(ev))
				_, _ = fmt.Fprintf(w, "id: %d\nevent: pipeline\ndata: %s\n\n", ev.ID, b)
				lastEventID = ev.ID
			}
		}
		items, newest := s.feed.after(lastSeq)
		for _, it := range items {
			b, _ := json.Marshal(guard.clean(it))
			_, _ = fmt.Fprintf(w, "event: log\ndata: %s\n\n", b)
		}
		lastSeq = newest
		b, _ := json.Marshal(guard.clean(s.run.snapshot()))
		_, _ = fmt.Fprintf(w, "event: run\ndata: %s\n\n", b)
		// Only a change is sent: the panels reload the state of the scripts on it.
		if job, err := s.activeScript(r.Context()); err == nil {
			if b, _ := json.Marshal(guard.clean(job)); string(b) != script {
				script = string(b)
				_, _ = fmt.Fprintf(w, "event: script\ndata: %s\n\n", b)
			}
		}
		flusher.Flush()

		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
		}
	}
}
