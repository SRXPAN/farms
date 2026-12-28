package server

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image/jpeg"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"farms/internal/models"
)

func (s *Server) coverRoutes() {
	s.mux.HandleFunc("POST /api/variants/{id}/cover-export", s.handleCoverExport)
	s.mux.HandleFunc("POST /api/variants/{id}/cover-revert", s.handleCoverRevert)
}

// handleCoverExport saves a user-designed JPEG cover without overwriting previous files and keeps one rollback copy (UX8).
func (s *Server) handleCoverExport(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !models.IsValidSafeID(id) {
		invalid(w)
		return
	}
	var body struct {
		DataURL string `json:"data_url"`
		Title   string `json:"title"`
		Folder  string `json:"folder"`
		Apply   bool   `json:"apply"`
	}
	if decodeJSON(r, &body) != nil || !strings.HasPrefix(body.DataURL, "data:image/jpeg;base64,") {
		writeErr(w, http.StatusBadRequest, errors.New("очікується JPEG-обкладинка"))
		return
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(body.DataURL, "data:image/jpeg;base64,"))
	if err != nil || len(raw) == 0 || len(raw) > 8<<20 {
		writeErr(w, http.StatusBadRequest, errors.New("некоректний або завеликий файл обкладинки"))
		return
	}
	if _, err := jpeg.DecodeConfig(bytes.NewReader(raw)); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("файл не є дійсним JPEG"))
		return
	}
	v, err := s.opts.Store.GetVariantView(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, errors.New("відео не знайдено"))
		return
	}
	folder := strings.TrimSpace(body.Folder)
	if folder == "" {
		folder = videosFolder()
	}
	if folder == "" {
		writeErr(w, http.StatusConflict, errors.New("виберіть папку для обкладинки"))
		return
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		writeErr(w, http.StatusConflict, errors.New("не вдалося відкрити папку для обкладинки"))
		return
	}
	base := safeFileName(body.Title)
	var saved string
	for n := 1; n <= 200; n++ {
		name := base + " (обкладинка)"
		if n > 1 {
			name = fmt.Sprintf("%s (обкладинка %d)", base, n)
		}
		target := filepath.Join(folder, name+".jpg")
		if err := writeBytesExclusive(target, raw); err == nil {
			saved = target
			break
		} else if !errors.Is(err, os.ErrExist) {
			writeErr(w, http.StatusConflict, errors.New("не вдалося записати обкладинку"))
			return
		}
	}
	if saved == "" {
		writeErr(w, http.StatusConflict, errors.New("у папці вже забагато обкладинок із такою назвою"))
		return
	}
	if body.Apply {
		revDir := filepath.Join(s.opts.Root, "data", "revisions", id)
		_ = os.MkdirAll(revDir, 0o755)
		if oldCover, err := s.safeProjectPath(s.mediaPath(r.Context(), v, deref(v.CoverPath), "cover.jpg")); err == nil {
			if prev, err := os.ReadFile(oldCover); err == nil {
				bak := filepath.Join(revDir, fmt.Sprintf("cover-prev-%d.jpg", time.Now().UnixNano()))
				_ = writeBytesExclusive(bak, prev)
			}
			_ = os.WriteFile(oldCover, raw, 0o600)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"saved": saved, "bytes": len(raw), "applied": body.Apply})
}

func (s *Server) handleCoverRevert(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !models.IsValidSafeID(id) {
		invalid(w)
		return
	}
	v, err := s.opts.Store.GetVariantView(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, errors.New("відео не знайдено"))
		return
	}
	revDir := filepath.Join(s.opts.Root, "data", "revisions", id)
	entries, err := os.ReadDir(revDir)
	if err != nil {
		writeErr(w, http.StatusNotFound, errors.New("попередньої обкладинки немає"))
		return
	}
	latest := ""
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "cover-prev-") && strings.HasSuffix(e.Name(), ".jpg") && e.Name() > latest {
			latest = e.Name()
		}
	}
	if latest == "" {
		writeErr(w, http.StatusNotFound, errors.New("попередньої обкладинки немає"))
		return
	}
	prev, err := os.ReadFile(filepath.Join(revDir, latest))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, errors.New("не вдалося прочитати попередню обкладинку"))
		return
	}
	cover, err := s.safeProjectPath(s.mediaPath(r.Context(), v, deref(v.CoverPath), "cover.jpg"))
	if err != nil {
		writeErr(w, http.StatusNotFound, errors.New("файл обкладинки відсутній"))
		return
	}
	if err := os.WriteFile(cover, prev, 0o600); err != nil {
		writeErr(w, http.StatusInternalServerError, errors.New("не вдалося повернути обкладинку"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
