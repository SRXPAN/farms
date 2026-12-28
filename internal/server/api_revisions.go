package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"farms/internal/models"
)

type variantRevisionRecord struct {
	ID         string `json:"id"`
	VariantID  string `json:"variant_id"`
	CreatedAt  string `json:"created_at"`
	Actor      string `json:"actor"`
	Summary    string `json:"summary"`
	HasVideo   bool   `json:"has_video"`
	HasSRT     bool   `json:"has_srt"`
	ScriptJSON string `json:"script_json,omitempty"`
}

func (s *Server) revisionRoutes() {
	s.mux.HandleFunc("GET /api/variants/{id}/revisions", s.handleListRevisions)
	s.mux.HandleFunc("POST /api/variants/{id}/revisions/snapshot", s.handleSnapshotRevision)
	s.mux.HandleFunc("POST /api/variants/{id}/revisions/{rev}/restore", s.handleRestoreRevision)
}

func (s *Server) variantRevDir(id string) string {
	return filepath.Join(s.opts.Root, "data", "revisions", id)
}

func (s *Server) snapshotVariant(id, actor, summary string, r *http.Request) (variantRevisionRecord, error) {
	v, err := s.opts.Store.GetVariantView(r.Context(), id)
	if err != nil {
		return variantRevisionRecord{}, err
	}
	revID := fmt.Sprintf("rev_%d", time.Now().UTC().UnixNano())
	dir := filepath.Join(s.variantRevDir(id), revID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return variantRevisionRecord{}, err
	}
	rec := variantRevisionRecord{
		ID:         revID,
		VariantID:  id,
		CreatedAt:  time.Now().UTC().Format(time.RFC3339),
		Actor:      actor,
		Summary:    summary,
		ScriptJSON: v.ScriptJSON,
	}
	if vp, err := s.safeProjectPath(s.mediaPath(r.Context(), v, deref(v.VideoPath), "video.mp4")); err == nil {
		if sum, err := fileSum(vp); err == nil {
			if copyFileExclusive(vp, filepath.Join(dir, "video.mp4"), sum) == nil {
				rec.HasVideo = true
			}
		}
	}
	if srt := s.subtitles(r.Context(), v, "srt"); srt != "" {
		if writeBytesExclusive(filepath.Join(dir, "subs.srt"), []byte(srt)) == nil {
			rec.HasSRT = true
		}
	}
	meta, _ := json.Marshal(rec)
	if err := writeBytesExclusive(filepath.Join(dir, "meta.json"), meta); err != nil {
		return variantRevisionRecord{}, err
	}
	return rec, nil
}

func (s *Server) handleListRevisions(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !models.IsValidSafeID(id) {
		invalid(w)
		return
	}
	entries, err := os.ReadDir(s.variantRevDir(id))
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"revisions": []variantRevisionRecord{}})
		return
	}
	out := make([]variantRevisionRecord, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), "rev_") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(s.variantRevDir(id), e.Name(), "meta.json"))
		if err != nil {
			continue
		}
		var rec variantRevisionRecord
		if json.Unmarshal(raw, &rec) == nil {
			out = append(out, rec)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
	writeJSON(w, http.StatusOK, map[string]any{"revisions": out})
}

func (s *Server) handleSnapshotRevision(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !models.IsValidSafeID(id) {
		invalid(w)
		return
	}
	var body struct {
		Summary string `json:"summary"`
	}
	_ = decodeJSON(r, &body)
	if body.Summary == "" {
		body.Summary = "Збережена копія перед зміною"
	}
	rec, err := s.snapshotVariant(id, "Автор", body.Summary, r)
	if err != nil {
		writeErr(w, http.StatusConflict, errors.New("не вдалося зберегти копію версії"))
		return
	}
	writeJSON(w, http.StatusCreated, rec)
}

// handleRestoreRevision non-destructively snapshots the current state and restores an older revision locally.
// It never sends external requests or cancels prior external publications.
func (s *Server) handleRestoreRevision(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	rev := r.PathValue("rev")
	if !models.IsValidSafeID(id) || !strings.HasPrefix(rev, "rev_") || !models.IsValidSafeID(rev) {
		invalid(w)
		return
	}
	dir := filepath.Join(s.variantRevDir(id), rev)
	raw, err := os.ReadFile(filepath.Join(dir, "meta.json"))
	if err != nil {
		writeErr(w, http.StatusNotFound, errors.New("цю версію не знайдено"))
		return
	}
	var target variantRevisionRecord
	if json.Unmarshal(raw, &target) != nil {
		writeErr(w, http.StatusInternalServerError, errors.New("пошкоджений опис версії"))
		return
	}
	// Preserve current version before rolling back so rollback is always reversible.
	backupRec, _ := s.snapshotVariant(id, "Система", "Знімок перед відкатом до "+rev, r)
	v, err := s.opts.Store.GetVariantView(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, errors.New("відео не знайдено"))
		return
	}
	if target.HasVideo {
		dst, err := s.safeProjectPath(s.mediaPath(r.Context(), v, deref(v.VideoPath), "video.mp4"))
		if err == nil {
			if data, err := os.ReadFile(filepath.Join(dir, "video.mp4")); err == nil {
				_ = os.WriteFile(dst, data, 0o600)
			}
		}
	}
	if _, err := s.opts.Store.Writer().ExecContext(r.Context(),
		`UPDATE variants SET script_json=?, status='REVIEW_BUFFER', updated_at=? WHERE id=?`,
		target.ScriptJSON, time.Now().UTC().Format(time.RFC3339), id); err != nil {
		writeErr(w, http.StatusInternalServerError, errors.New("не вдалося відновити версію"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"restored":      rev,
		"backup_rev":    backupRec.ID,
		"external_note": "Відкат локального монтажу не скасовує попередньої зовнішньої публікації.",
	})
}
