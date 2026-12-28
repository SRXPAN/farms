package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"farms/internal/db"
	"farms/internal/models"
)

type variantExportSummary struct {
	VariantID  string              `json:"variant_id"`
	BrandID    string              `json:"brand_id"`
	Revision   string              `json:"revision"`
	SavedPath  string              `json:"saved_path"`
	FolderPath string              `json:"folder_path"`
	FileName   string              `json:"file_name"`
	State      string              `json:"state"` // saved | moved | unsaved
	MP4SHA256  string              `json:"mp4_sha256,omitempty"`
	Files      []firstRunSavedFile `json:"files"`
	ExportedAt string              `json:"exported_at"`
}

func (s *Server) videoReviewRoutes() {
	s.mux.HandleFunc("GET /api/exports", s.handleListExports)
	s.mux.HandleFunc("POST /api/variants/{id}/export-local", s.handleVariantExportLocal)
	s.mux.HandleFunc("POST /api/variants/{id}/show-export", s.handleVariantShowExport)
	s.mux.HandleFunc("GET /api/variants/{id}/notes", s.handleGetReviewNotes)
	s.mux.HandleFunc("PUT /api/variants/{id}/notes", s.handleSaveReviewNotes)
	s.mux.HandleFunc("POST /api/variants/{id}/subs-export", s.handleSubsExport)
}

func buildExportSummary(rec db.VariantExport) variantExportSummary {
	out := variantExportSummary{
		VariantID:  rec.VariantID,
		BrandID:    rec.BrandID,
		Revision:   rec.Revision,
		SavedPath:  rec.SavedPath,
		FolderPath: rec.FolderPath,
		FileName:   filepath.Base(rec.SavedPath),
		State:      "saved",
		MP4SHA256:  rec.MP4SHA256,
		ExportedAt: rec.ExportedAt,
		Files:      []firstRunSavedFile{},
	}
	_ = json.Unmarshal([]byte(rec.FilesJSON), &out.Files)
	if rec.SavedPath == "" {
		out.State = "unsaved"
		return out
	}
	if _, err := os.Stat(rec.SavedPath); err != nil {
		out.State = "moved"
	}
	return out
}

func (s *Server) handleListExports(w http.ResponseWriter, r *http.Request) {
	brandID := r.URL.Query().Get("brand_id")
	if brandID != "" && !models.IsValidSafeID(brandID) {
		invalid(w)
		return
	}
	rows, err := s.opts.Store.ListVariantExports(r.Context(), brandID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, errors.New("не вдалося прочитати історію збережень"))
		return
	}
	out := make([]variantExportSummary, 0, len(rows))
	for _, rec := range rows {
		out = append(out, buildExportSummary(rec))
	}
	writeJSON(w, http.StatusOK, map[string]any{"exports": out})
}

func (s *Server) persistVariantExport(ctx context.Context, variantID, brandID, revision, savedPath string, files []firstRunSavedFile) {
	if variantID == "" || savedPath == "" {
		return
	}
	if revision == "" {
		revision = "v1"
	}
	mp4Sum := ""
	for _, f := range files {
		if f.Ext == ".mp4" && f.SHA256 != "" {
			mp4Sum = f.SHA256
			break
		}
	}
	raw, _ := json.Marshal(files)
	_ = s.opts.Store.SaveVariantExport(ctx, db.VariantExport{
		VariantID:  variantID,
		BrandID:    brandID,
		Revision:   revision,
		SavedPath:  savedPath,
		FolderPath: filepath.Dir(savedPath),
		MP4SHA256:  mp4Sum,
		FilesJSON:  string(raw),
		ExportedAt: db.FormatTime(time.Now()),
	})
}

// handleVariantExportLocal exports any finished variant to a local folder using F14 collision-safe writes without approving or publishing.
func (s *Server) handleVariantExportLocal(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !models.IsValidSafeID(id) {
		invalid(w)
		return
	}
	var body struct {
		PickFolder bool   `json:"pick_folder"`
		Title      string `json:"title"`
	}
	if r.ContentLength != 0 && decodeJSON(r, &body) != nil {
		invalid(w)
		return
	}
	v, err := s.opts.Store.GetVariantView(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, errors.New("відео не знайдено"))
		return
	}
	folder := videosFolder()
	if prev, ok, _ := s.opts.Store.LatestVariantExport(r.Context(), id); ok && prev.FolderPath != "" {
		folder = prev.FolderPath
	}
	if body.PickFolder {
		chosen, err := s.desk.pick(r.Context(), pickAsk{Kind: "folder", Title: "Куди зберегти відео", Start: folder})
		if err != nil {
			writeErr(w, http.StatusConflict, err)
			return
		}
		if chosen == "" {
			writeJSON(w, http.StatusOK, map[string]any{"canceled": true})
			return
		}
		folder = chosen
	}
	title := strings.TrimSpace(body.Title)
	if title == "" {
		var sc struct {
			Hook  string `json:"hook_text"`
			Angle string `json:"angle_title"`
		}
		_ = json.Unmarshal([]byte(v.ScriptJSON), &sc)
		if sc.Hook != "" {
			title = sc.Hook
		} else if sc.Angle != "" {
			title = sc.Angle
		} else {
			title = "Відео " + id
		}
	}
	saved, files, err := s.firstRunCopy(r.Context(), firstRunDoc{Variant: id, Title: title, Folder: folder})
	if err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	rev := v.UpdatedAt
	if rev == "" {
		rev = "v1"
	}
	s.persistVariantExport(r.Context(), id, v.BrandID, rev, saved, files)
	rec, _, _ := s.opts.Store.LatestVariantExport(r.Context(), id)
	writeJSON(w, http.StatusOK, buildExportSummary(rec))
}

func (s *Server) handleVariantShowExport(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !models.IsValidSafeID(id) {
		invalid(w)
		return
	}
	rec, ok, err := s.opts.Store.LatestVariantExport(r.Context(), id)
	if err != nil || !ok || rec.SavedPath == "" {
		writeErr(w, http.StatusNotFound, errors.New("це відео ще не збережено на ПК"))
		return
	}
	if _, err := os.Stat(rec.SavedPath); err != nil {
		writeErr(w, http.StatusNotFound, errors.New("файл переміщено або видалено, збережіть його ще раз"))
		return
	}
	s.desk.reveal(rec.SavedPath)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleGetReviewNotes(w http.ResponseWriter, r *http.Request) {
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
	rev := r.URL.Query().Get("revision")
	if rev == "" {
		rev = v.UpdatedAt
	}
	note, ok, err := s.opts.Store.GetVariantReviewNote(r.Context(), v.BrandID, id, rev)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, errors.New("не вдалося прочитати позначки"))
		return
	}
	if !ok {
		note = db.VariantReviewNote{BrandID: v.BrandID, VariantID: id, Revision: rev, CuesJSON: "[]", BookmarksJSON: "[]", ChecksJSON: "[]"}
	}
	writeJSON(w, http.StatusOK, note)
}

func (s *Server) handleSaveReviewNotes(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !models.IsValidSafeID(id) {
		invalid(w)
		return
	}
	var body struct {
		Revision  string          `json:"revision"`
		Cues      json.RawMessage `json:"cues"`
		Bookmarks json.RawMessage `json:"bookmarks"`
		Checks    json.RawMessage `json:"checks"`
	}
	if decodeJSON(r, &body) != nil {
		invalid(w)
		return
	}
	v, err := s.opts.Store.GetVariantView(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, errors.New("відео не знайдено"))
		return
	}
	rev := body.Revision
	if rev == "" {
		rev = v.UpdatedAt
	}
	note := db.VariantReviewNote{
		BrandID:       v.BrandID,
		VariantID:     id,
		Revision:      rev,
		CuesJSON:      rawOrEmptyArray(body.Cues),
		BookmarksJSON: rawOrEmptyArray(body.Bookmarks),
		ChecksJSON:    rawOrEmptyArray(body.Checks),
		UpdatedAt:     db.FormatTime(time.Now()),
	}
	if err := s.opts.Store.SaveVariantReviewNote(r.Context(), note); err != nil {
		writeErr(w, http.StatusInternalServerError, errors.New("не вдалося зберегти позначки"))
		return
	}
	writeJSON(w, http.StatusOK, note)
}

func rawOrEmptyArray(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return "[]"
	}
	return string(raw)
}

// handleSubsExport formats edited phrases into SRT or VTT without touching the MP4 file.
func (s *Server) handleSubsExport(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !models.IsValidSafeID(id) {
		invalid(w)
		return
	}
	var body struct {
		Format string `json:"format"` // srt | vtt
		Cues   []struct {
			Start float64 `json:"start"`
			End   float64 `json:"end"`
			Text  string  `json:"text"`
		} `json:"cues"`
	}
	if decodeJSON(r, &body) != nil || (body.Format != "srt" && body.Format != "vtt") || len(body.Cues) == 0 {
		invalid(w)
		return
	}
	var sb strings.Builder
	sep := ","
	if body.Format == "vtt" {
		sb.WriteString("WEBVTT\r\n\r\n")
		sep = "."
	}
	for i, c := range body.Cues {
		if body.Format == "srt" {
			fmt.Fprintf(&sb, "%d\r\n", i+1)
		}
		fmt.Fprintf(&sb, "%s --> %s\r\n%s\r\n\r\n", formatCaptionTS(c.Start, sep), formatCaptionTS(c.End, sep), strings.TrimSpace(c.Text))
	}
	ctype := "text/plain; charset=utf-8"
	if body.Format == "vtt" {
		ctype = "text/vtt; charset=utf-8"
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.%s"`, id, body.Format))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(sb.String()))
}

func formatCaptionTS(sec float64, sep string) string {
	if sec < 0 {
		sec = 0
	}
	ms := int64(sec*1000 + 0.5)
	h := ms / 3600000
	ms %= 3600000
	m := ms / 60000
	ms %= 60000
	s := ms / 1000
	ms %= 1000
	return fmt.Sprintf("%02d:%02d:%02d%s%03d", h, m, s, sep, ms)
}
