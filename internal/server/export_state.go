package server

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"time"

	"farms/internal/db"
)

// exportBudget is how long one answer may read saved videos. The rest is read by the next one.
var exportBudget = 1500 * time.Millisecond

type fileMark struct {
	size int64
	mod  time.Time
	sum  string
}

// sumCache remembers the fingerprint of a file until its size or its time changes.
type sumCache struct {
	mu   sync.Mutex
	seen map[string]fileMark
}

// of returns the fingerprint of a file. It is empty with ok=true when the deadline has passed and the file has not been read.
func (c *sumCache) of(path string, deadline time.Time) (sum string, ok bool) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	path = filepath.Clean(path)
	c.mu.Lock()
	known, found := c.seen[path]
	c.mu.Unlock()
	if found && known.size == info.Size() && known.mod.Equal(info.ModTime()) {
		return known.sum, true
	}
	if !deadline.IsZero() && time.Now().After(deadline) {
		return "", true
	}
	if sum, err = fileSum(path); err != nil {
		return "", false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.seen == nil || len(c.seen) > 4096 {
		c.seen = map[string]fileMark{}
	}
	c.seen[path] = fileMark{info.Size(), info.ModTime(), sum}
	return sum, true
}

// exportState compares the file in the folder of the person with the saved one and with the present video.
// saved: the same bytes. outdated: the saved bytes, and the program has a newer video. changed: other bytes stand there.
// moved: there is no file. checking: not read yet.
func (s *Server) exportState(ctx context.Context, rec db.VariantExport, deadline time.Time) string {
	if rec.SavedPath == "" {
		return "unsaved"
	}
	have, ok := s.sums.of(rec.SavedPath, deadline)
	switch {
	case !ok:
		return "moved"
	case have == "":
		return "checking"
	case rec.MP4SHA256 != "" && have != rec.MP4SHA256:
		return "changed"
	}
	v, err := s.opts.Store.GetVariantView(ctx, rec.VariantID)
	if err != nil {
		return "saved" // the video is deleted, its file stays
	}
	video, err := s.safeProjectPath(s.mediaPath(ctx, v, deref(v.VideoPath), "video.mp4"))
	if err != nil {
		return "saved" // the working copy is cleaned up, there is nothing newer
	}
	now, ok := s.sums.of(video, deadline)
	switch {
	case ok && now == "":
		return "checking"
	case ok && now != have && rec.MP4SHA256 == "":
		return "changed"
	case ok && now != have:
		return "outdated"
	}
	return "saved"
}
