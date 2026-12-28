package server

import (
	"context"
	"net/http"
	"os"
	"path/filepath"

	"farms/internal/db"
	"farms/internal/outbox"
)

// subtitles returns the captions of a finished video as "srt" or "vtt": the ready file or one made of the karaoke.
func (s *Server) subtitles(ctx context.Context, v db.VariantView, kind string) string {
	vp := deref(v.VideoPath)
	var dirs []string
	if vp != "" {
		dirs = append(dirs, filepath.Dir(vp))
	}
	if mp := s.mediaPath(ctx, v, vp, "video.mp4"); mp != "" {
		if d := filepath.Dir(mp); len(dirs) == 0 || dirs[0] != d {
			dirs = append(dirs, d)
		}
	}
	read := func(dir, name string) string {
		safe, err := s.safeProjectPath(filepath.Join(dir, name))
		if err != nil {
			return ""
		}
		raw, err := os.ReadFile(safe)
		if err != nil {
			return ""
		}
		return string(raw)
	}
	for _, d := range dirs {
		if text := read(d, "subs."+kind); text != "" {
			return text
		}
	}
	var seconds float64
	if v.DurationSec != nil {
		seconds = *v.DurationSec
	}
	for _, d := range dirs {
		if ass := read(d, "subs.ass"); ass != "" {
			if kind == "vtt" {
				return outbox.VTT(ass, seconds)
			}
			return outbox.SRT(ass, seconds)
		}
	}
	return ""
}

func (s *Server) serveEditorSubs(w http.ResponseWriter, r *http.Request, v db.VariantView, kind string) {
	body, ctype := s.subtitles(r.Context(), v, kind), "text/plain; charset=utf-8"
	if body == "" {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if kind == "vtt" {
		ctype = "text/vtt; charset=utf-8"
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Disposition", `attachment; filename="subs.`+kind+`"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(body))
}
