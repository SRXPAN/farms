package server

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"

	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/outbox"
	"farms/internal/pipeline"
)

func (s *Server) deleteRoutes() {
	s.mux.HandleFunc("DELETE /api/variants/{id}", s.deleteItem("Відео", s.opts.Store.DeleteVideo))
	s.mux.HandleFunc("DELETE /api/topics/{id}", s.deleteItem("Тему", s.opts.Store.DeleteTopic))
	s.mux.HandleFunc("DELETE /api/sources/{id}", s.deleteItem("Джерело", s.opts.Store.DeleteSource))
}

// deleteItem removes an item for good. Rendering and publishing are locked out meanwhile, so neither
// can pick up the rows or the files halfway. The files go only after the database has committed.
func (s *Server) deleteItem(what string, remove func(context.Context, string) (db.DeletedItems, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !models.IsValidSafeID(id) {
			writeErr(w, http.StatusBadRequest, errors.New("некоректний ідентифікатор"))
			return
		}
		for _, stage := range []string{db.StageProduce, db.StagePublish} {
			lock, err := db.AcquireDaemonLock(db.StageLockPath(s.opts.LockPath, stage))
			if err != nil {
				writeErr(w, http.StatusConflict, errors.New("триває виробництво або публікація, повторіть після завершення"))
				return
			}
			defer lock.Release()
		}
		gone, err := remove(r.Context(), id)
		switch {
		case errors.Is(err, db.ErrItemMissing):
			writeErr(w, http.StatusNotFound, err)
			return
		case errors.Is(err, db.ErrKeepHistory), errors.Is(err, db.ErrItemBusy):
			writeErr(w, http.StatusConflict, err)
			return
		case err != nil:
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		note := ""
		if err := s.removeFiles(context.WithoutCancel(r.Context()), gone); err != nil {
			note = "Частину файлів залишено на диску"
			s.feed.add("warn", what+" видалено. "+note)
		} else {
			s.feed.add("info", what+" видалено")
		}
		s.invalidateStorage()
		writeJSON(w, http.StatusOK, map[string]any{"deleted": id, "videos": len(gone.Videos), "shots": len(gone.Shots), "note": note})
	}
}

func (s *Server) removeFiles(ctx context.Context, gone db.DeletedItems) error {
	var problems []error
	for _, v := range gone.Videos {
		problems = append(problems, s.removeDir("temp", v.SourceID, v.ID), s.removeDir("data", "revisions", v.ID))
		for _, p := range v.Packages {
			dir, day, _, err := outbox.PackageDir(s.opts.Root, p)
			if err == nil && filepath.Base(dir) == p.ID {
				err = s.removeDir("outbox", day, p.AccountID, p.ID)
			}
			problems = append(problems, err)
		}
	}
	problems = append(problems, pipeline.PruneShotFiles(ctx, s.opts.Store, s.opts.Root, gone.Shots))
	if gone.SourceID != "" {
		problems = append(problems, s.removeDir("temp", gone.SourceID), s.removeDir("data", "cache", gone.SourceID))
	}
	if gone.TopicID != "" { // shots/ may still hold files shared with a clone in another topic
		problems = append(problems, s.removeDir("data", "assets", "topics", gone.TopicID, "sheets"))
		for _, sub := range []string{"shots/thumbs", "shots", ""} {
			_ = os.Remove(filepath.Join(s.opts.Root, "data", "assets", "topics", gone.TopicID, filepath.FromSlash(sub))) // empty folders only
		}
	}
	return errors.Join(problems...)
}

// removeDir deletes one folder below the project root. OpenRoot refuses links that lead outside.
func (s *Server) removeDir(parts ...string) error {
	for _, p := range parts[1:] {
		if !models.IsValidSafeID(p) {
			return errors.New("небезпечний шлях для видалення")
		}
	}
	root, err := os.OpenRoot(s.opts.Root)
	if err != nil {
		return err
	}
	defer root.Close()
	return root.RemoveAll(filepath.Join(parts...))
}
