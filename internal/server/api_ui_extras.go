package server

import (
	"context"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"farms/internal/dupes"
	"farms/internal/models"
	"farms/internal/outbox"
	"farms/internal/toolchain"
)

const (
	maxDupesScanItems = 60
	maxFactPreviewLen = 600
)

var cleanableTempEntries = []string{
	"ui_audit",
	"ui_redesign_audit",
	"ui_studio_audit",
	"repomix",
	"vmaf",
	"studio",
	"DEEP_GIT_AND_GAP_AUDIT.md",
}

var protectedLogFiles = map[string]bool{
	"desktop_backend.log": true,
	"desktop_update.log":  true,
}

func (s *Server) uiExtrasRoutes() {
	s.mux.HandleFunc("GET /api/studio/script/facts", s.handleScriptFacts)
	s.mux.HandleFunc("GET /api/media/duplicates-report", s.handleDuplicatesReport)
	s.mux.HandleFunc("GET /api/system/changelog", s.handleSystemChangelog)
	s.mux.HandleFunc("POST /api/maintenance/logs/clean", s.handleLogsClean)
}

func (s *Server) handleScriptFacts(w http.ResponseWriter, r *http.Request) {
	topicID := strings.TrimSpace(r.URL.Query().Get("topic_id"))
	if topicID == "" {
		writeJSON(w, http.StatusOK, map[string]any{"fact": nil})
		return
	}
	if !models.IsValidSafeID(topicID) {
		http.Error(w, "bad topic_id", http.StatusBadRequest)
		return
	}
	fact, err := s.opts.Store.GetArticleFactByTopic(r.Context(), topicID)
	if err != nil || fact == nil {
		writeJSON(w, http.StatusOK, map[string]any{"fact": nil})
		return
	}
	preview := strings.TrimSpace(fact.ExtractedText)
	if runes := []rune(preview); len(runes) > maxFactPreviewLen {
		preview = string(runes[:maxFactPreviewLen]) + "…"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"fact": map[string]any{
			"feed_item_id":   fact.FeedItemID,
			"source_url":     fact.SourceURL,
			"domain":         fact.Domain,
			"title":          fact.Title,
			"author":         fact.Author,
			"published_date": fact.PublishedDate,
			"headline_only":  fact.HeadlineOnly,
			"extracted_text": preview,
			"extracted_at":   fact.ExtractedAt,
		},
	})
}

func (s *Server) handleDuplicatesReport(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	ff, _, err := toolchain.Resolve(s.opts.Root).LookPath("ffmpeg")
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"total_checked": 0,
			"skipped":       0,
			"groups":        []any{},
			"method":        "unavailable",
			"duration_ms":   time.Since(start).Milliseconds(),
			"note":          "FFmpeg не знайдено",
		})
		return
	}
	media, err := s.opts.Store.ReportMedia(ctx)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if len(media) > maxDupesScanItems {
		media = media[:maxDupesScanItems]
	}
	var ids []string
	for _, m := range media {
		if m.Kind == "video" {
			ids = append(ids, m.ID)
		}
	}
	packages := map[string]string{}
	if pubs, err := s.opts.Store.ListVariantPackages(ctx, ids); err == nil {
		for _, p := range pubs {
			if dir, _, _, err := outbox.PackageDir(s.opts.Root, p); err == nil && packages[p.VariantID] == "" {
				packages[p.VariantID] = filepath.Join(dir, "video.mp4")
			}
		}
	}
	prints := map[dupes.Item][]uint64{}
	skipped := 0
	for _, m := range media {
		if ctx.Err() != nil {
			break
		}
		p := m.Path
		if !filepath.IsAbs(p) {
			p = filepath.Join(s.opts.Root, p)
		}
		if _, statErr := os.Stat(p); statErr != nil && packages[m.ID] != "" {
			p = packages[m.ID]
		}
		if _, statErr := os.Stat(p); statErr != nil || m.DurationSec <= 0 {
			skipped++
			continue
		}
		h, fErr := dupes.Fingerprint(ctx, ff, p, 8, m.DurationSec)
		if fErr != nil {
			skipped++
			continue
		}
		prints[dupes.Item{Kind: m.Kind, ID: m.ID, Path: filepath.Base(p)}] = h
	}
	pairs := dupes.Find(prints)
	if pairs == nil {
		pairs = []dupes.Pair{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"total_checked": len(prints),
		"skipped":       skipped,
		"groups":        pairs,
		"method":        "dhash-8f",
		"duration_ms":   time.Since(start).Milliseconds(),
		"read_only":     true,
	})
}

type changelogCommit struct {
	Hash    string `json:"hash"`
	Date    string `json:"date"`
	Subject string `json:"subject"`
}

func (s *Server) handleSystemChangelog(w http.ResponseWriter, r *http.Request) {
	commits := readRecentCommits(r.Context(), s.opts.Root, 6)
	writeJSON(w, http.StatusOK, map[string]any{"commits": commits})
}

func readRecentCommits(ctx context.Context, root string, limit int) []changelogCommit {
	out := []changelogCommit{}
	gitPath, _, err := toolchain.Resolve(root).LookPath("git")
	if err != nil {
		return out
	}
	cctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, gitPath, "log", "-n", "6", "--format=%h%x09%cs%x09%s")
	cmd.Dir = root
	raw, err := cmd.Output()
	if err != nil {
		return out
	}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		parts := strings.SplitN(strings.TrimSpace(line), "\t", 3)
		if len(parts) != 3 {
			continue
		}
		out = append(out, changelogCommit{Hash: parts[0], Date: parts[1], Subject: parts[2]})
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

func (s *Server) handleLogsClean(w http.ResponseWriter, _ *http.Request) {
	removedFiles := 0
	var freedBytes int64

	tempDir := filepath.Join(s.opts.Root, "temp")
	for _, name := range cleanableTempEntries {
		target := filepath.Join(tempDir, name)
		info, err := os.Lstat(target)
		if err != nil {
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		files, bytes := measurePath(target)
		if err := os.RemoveAll(target); err == nil {
			removedFiles += files
			freedBytes += bytes
		}
	}

	logsDir := filepath.Join(s.opts.Root, "logs")
	if entries, err := os.ReadDir(logsDir); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			name := e.Name()
			if protectedLogFiles[strings.ToLower(name)] {
				continue
			}
			info, err := e.Info()
			if err != nil {
				continue
			}
			lower := strings.ToLower(name)
			if strings.HasSuffix(lower, ".log.old") || (strings.HasSuffix(lower, ".log") && info.Size() == 0) {
				target := filepath.Join(logsDir, name)
				if err := os.Remove(target); err == nil {
					removedFiles++
					freedBytes += info.Size()
				}
			}
		}
	}

	if removedFiles > 0 {
		s.feed.add("info", "Очищено старі логи й аудити")
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"removed_files": removedFiles,
		"freed_bytes":   freedBytes,
	})
}

func measurePath(target string) (int, int64) {
	var files int
	var bytes int64
	_ = filepath.WalkDir(target, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, iErr := d.Info(); iErr == nil {
			files++
			bytes += info.Size()
		}
		return nil
	})
	return files, bytes
}
