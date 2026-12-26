package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"

	"farms/internal/db"
	"farms/internal/models"
)

func (s *Server) passportRoutes() {
	s.mux.HandleFunc("GET /api/variants/{id}/passport", s.handleVariantPassport)
}

func (s *Server) handleVariantPassport(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !models.IsValidSafeID(id) {
		http.Error(w, "bad id", http.StatusBadRequest)
		return
	}
	v, err := s.opts.Store.GetVariantView(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	vp := deref(v.VideoPath)
	dirs := s.variantMediaDirs(r, v, vp)
	hasSRT := s.variantHasSub(dirs, "subs.srt") || s.variantHasSub(dirs, "subs.ass")
	hasVTT := s.variantHasSub(dirs, "subs.vtt") || s.variantHasSub(dirs, "subs.ass")

	for _, d := range dirs {
		safe, sErr := s.safeProjectPath(filepath.Join(d, "passport.json"))
		if sErr != nil {
			continue
		}
		raw, rErr := os.ReadFile(safe)
		if rErr != nil {
			continue
		}
		var doc map[string]any
		if json.Unmarshal(raw, &doc) == nil {
			writeJSON(w, http.StatusOK, map[string]any{
				"available": true,
				"source":    "outbox",
				"passport":  doc,
				"has_srt":   hasSRT,
				"has_vtt":   hasVTT,
			})
			return
		}
	}

	p, err := s.opts.Store.BuildVideoPassport(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"available": false,
			"source":    "none",
			"passport":  nil,
			"has_srt":   hasSRT,
			"has_vtt":   hasVTT,
		})
		return
	}
	scrubPassportForUI(&p)
	writeJSON(w, http.StatusOK, map[string]any{
		"available": true,
		"source":    "live",
		"passport":  p,
		"has_srt":   hasSRT,
		"has_vtt":   hasVTT,
	})
}

func (s *Server) variantMediaDirs(r *http.Request, v db.VariantView, vp string) []string {
	var dirs []string
	if vp != "" {
		dirs = append(dirs, filepath.Dir(vp))
	}
	if mp := s.mediaPath(r.Context(), v, vp, "video.mp4"); mp != "" {
		d := filepath.Dir(mp)
		if len(dirs) == 0 || dirs[0] != d {
			dirs = append(dirs, d)
		}
	}
	return dirs
}

func (s *Server) variantHasSub(dirs []string, name string) bool {
	for _, d := range dirs {
		if safe, err := s.safeProjectPath(filepath.Join(d, name)); err == nil {
			if info, sErr := os.Stat(safe); sErr == nil && !info.IsDir() && info.Size() > 0 {
				return true
			}
		}
	}
	return false
}

func scrubPassportForUI(p *db.VideoPassport) {
	cleaned := make([]string, 0, len(p.FactSources))
	for _, u := range p.FactSources {
		if c := db.SanitizeSourceURL(u); c != "" {
			cleaned = append(cleaned, c)
		}
	}
	p.FactSources = cleaned
	for i := range p.FactDetails {
		p.FactDetails[i].SourceURL = db.SanitizeSourceURL(p.FactDetails[i].SourceURL)
	}
	for i := range p.Shots {
		p.Shots[i].FilePath = ""
		p.Shots[i].SourceURL = db.SanitizeSourceURL(p.Shots[i].SourceURL)
	}
	for _, group := range [][]map[string]any{p.Audio, p.QCChecks} {
		for _, m := range group {
			if m == nil {
				continue
			}
			for _, k := range []string{"file_path", "abs_path", "local_path", "path"} {
				delete(m, k)
			}
			for _, k := range []string{"url", "source_url"} {
				if raw, ok := m[k].(string); ok {
					m[k] = db.SanitizeSourceURL(raw)
				}
			}
		}
	}
}
