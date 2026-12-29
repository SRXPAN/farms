package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/pipeline"
)

func (s *Server) revisionRoutes() {
	s.mux.HandleFunc("GET /api/variants/{id}/revisions", s.handleListRevisions)
	s.mux.HandleFunc("POST /api/variants/{id}/revisions/snapshot", s.handleSnapshotRevision)
	s.mux.HandleFunc("POST /api/variants/{id}/revisions/{rev}/restore", s.handleRestoreRevision)
}

// revisionCard is one kept version on the screen.
type revisionCard struct {
	ID        string `json:"id"`
	CreatedAt string `json:"created_at"`
	Actor     string `json:"actor"`
	Summary   string `json:"summary"`
	HasVideo  bool   `json:"has_video"`
	Draft     bool   `json:"draft"`
	Whole     bool   `json:"whole"`
	Why       string `json:"why,omitempty"`
}

func (s *Server) handleListRevisions(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !models.IsValidSafeID(id) {
		invalid(w)
		return
	}
	row, err := s.opts.Store.RevisionRow(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, errors.New("відео не знайдено"))
		return
	}
	kept, err := s.revisions(id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, errors.New("збережені версії недоступні"))
		return
	}
	cards := make([]revisionCard, 0, len(kept))
	for _, rec := range kept {
		why := rec.broken(filepath.Join(s.variantRevDir(id), rec.ID))
		cards = append(cards, revisionCard{ID: rec.ID, CreatedAt: rec.CreatedAt, Actor: rec.Actor, Summary: rec.Summary, HasVideo: rec.HasVideo,
			Draft: rec.Draft, Whole: why == "", Why: why})
	}
	writeJSON(w, http.StatusOK, map[string]any{"revisions": cards, "seen": row.UpdatedAt, "replaceable": row.Replaceable()})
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
	coverMu.Lock() // a cover may be changed without a new version of the video
	defer coverMu.Unlock()
	rec, _, err := s.keepRevision(r.Context(), id, "Автор", body.Summary)
	if err != nil {
		slog.Warn("версію ролика не збережено", "variant_id", id, "err", err)
		writeErr(w, http.StatusConflict, errors.New("не вдалося зберегти копію версії. Перевірте вільне місце на диску й повторіть"))
		return
	}
	if err := s.pruneRevisions(id, time.Now()); err != nil { // the new copy is safe, only the place on the disk is not free
		slog.Warn("старі версії ролика не прибрано", "variant_id", id, "err", err)
	}
	writeJSON(w, http.StatusCreated, revisionCard{ID: rec.ID, CreatedAt: rec.CreatedAt, Actor: rec.Actor, Summary: rec.Summary, HasVideo: rec.HasVideo, Draft: rec.Draft, Whole: true})
}

// handleRestoreRevision brings a kept version back as a whole: the text, the film, the narration, the subtitles, the
// cover and the settings of the montage. The present version is kept first. Its files stay in place until the base
// has switched, so an error leaves it usable. Nothing is sent anywhere, and a published video is never changed.
func (s *Server) handleRestoreRevision(w http.ResponseWriter, r *http.Request) {
	id, rev := r.PathValue("id"), r.PathValue("rev")
	var body struct {
		Seen string `json:"seen"`
	}
	if !models.IsValidSafeID(id) || !strings.HasPrefix(rev, "rev_") || !models.IsValidSafeID(rev) || decodeJSON(r, &body) != nil {
		invalid(w)
		return
	}
	target, err := s.readRevision(id, rev)
	if errors.Is(err, os.ErrNotExist) {
		writeErr(w, http.StatusNotFound, errors.New("цю версію не знайдено"))
		return
	}
	if err != nil {
		writeErr(w, http.StatusConflict, errors.New("опис версії пошкоджено, ролик не змінено"))
		return
	}
	// Browsers may leave while the files are being copied. The switch is finished or undone, never cut in the middle.
	ctx := context.WithoutCancel(r.Context())
	coverMu.Lock()
	backup, err := s.restoreRevision(ctx, target, body.Seen)
	coverMu.Unlock()
	if err != nil {
		slog.Warn("версію ролика не повернуто", "variant_id", id, "revision", rev, "err", err)
		if !errors.Is(err, db.ErrRevisionChanged) {
			err = errors.New("версію не повернуто, поточний ролик не змінено. Причина: " + err.Error())
		}
		writeErr(w, http.StatusConflict, err)
		return
	}
	s.feed.add("info", "Повернуто збережену версію відео: "+id)
	out := map[string]any{"ok": true, "restored": rev, "backup_rev": backup.ID, "draft": target.Draft}
	if !target.Draft {
		out["check"], out["check_note"] = "started", "Версію повернуто. Програма перевіряє файл заново."
		if err := s.checkRestored(ctx, id); err != nil {
			out["check"], out["check_note"] = "waiting", "Версію повернуто, але перевірка не почалася: "+err.Error()+". Запустіть її у вікні контролю якості."
		}
	}
	writeJSON(w, http.StatusOK, out)
}

var (
	errRevisionKeep  = errors.New("не вдалося зберегти поточну версію")
	errRevisionFiles = errors.New("не вдалося замінити файли на диску")
)

func (s *Server) restoreRevision(ctx context.Context, target variantRevisionRecord, seen string) (variantRevisionRecord, error) {
	var none variantRevisionRecord
	id := target.VariantID
	present, err := s.opts.Store.RevisionRow(ctx, id)
	if err != nil {
		return none, errors.New("відео не знайдено")
	}
	if seen == "" || seen != present.UpdatedAt || !present.Replaceable() {
		return none, db.ErrRevisionChanged
	}
	v, err := s.opts.Store.GetVariantView(ctx, id)
	if err != nil {
		return none, errors.New("відео не знайдено")
	}
	workdir := s.workdir(v)
	dir, err := s.unpackRevision(target, workdir)
	if err != nil {
		return none, err
	}
	done := false
	defer func() {
		if !done {
			_ = os.RemoveAll(dir)
		}
	}()
	backup, before, err := s.keepRevision(ctx, id, "Система", "Збережено перед поверненням іншої версії")
	if errors.Is(err, db.ErrRevisionChanged) || err == nil && before.UpdatedAt != seen {
		return none, db.ErrRevisionChanged
	}
	if err != nil {
		slog.Warn("поточну версію не збережено", "variant_id", id, "err", err)
		return none, errRevisionKeep
	}
	next := *target.Row
	next.Video, next.Cover = "", ""
	for _, f := range target.Files {
		switch f.Name {
		case revisionVideo:
			next.Video = filepath.Join(dir, f.Name)
		case revisionCover:
			next.Cover = filepath.Join(dir, f.Name)
		}
	}
	voice, err := pipeline.PrepareVoice(workdir, dir, id, before.UpdatedAt)
	if err != nil {
		return none, errRevisionFiles
	}
	defer voice.Close()
	err = s.opts.Store.SwitchRevision(ctx, id, before, next, time.Now(), voice.Apply)
	if err != nil {
		if undo := voice.Undo(); undo != nil {
			slog.Error("озвучку поточної версії не повернуто", "variant_id", id, "err", undo)
		}
		if errors.Is(err, db.ErrRevisionChanged) {
			return none, err
		}
		slog.Warn("версію не перемкнуто", "variant_id", id, "err", err)
		return none, errRevisionFiles
	}
	done = true
	voice.Done()
	// The parts drawn for the other text and the unpacked files of the version before are of no use any more.
	_ = os.RemoveAll(filepath.Join(workdir, "stage"))
	if old := filepath.Dir(before.Video); filepath.Dir(old) == workdir && strings.HasPrefix(filepath.Base(old), "rev_") {
		_ = os.RemoveAll(old)
	}
	return backup, nil
}

// checkRestored starts the usual check of a finished file. It never repairs and never approves a returned version
// by the old answer.
func (s *Server) checkRestored(ctx context.Context, id string) error {
	v, err := s.opts.Store.GetVariantView(ctx, id)
	if err != nil {
		return err
	}
	opts, err := s.optionsFor(v.ScriptJSON)
	if err != nil {
		return err
	}
	revision := pipeline.RemountRevision(v)
	_, err = s.startJob("Перевірка "+v.ID, false, func(ctx context.Context) (*pipeline.RunSummary, string, error) {
		sum, err := pipeline.Recheck(ctx, opts, v.ID, revision)
		return &sum, "Перевірку завершено", err
	})
	return err
}
