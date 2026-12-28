package server

import (
	"context"
	"errors"
	"net/http"

	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/pipeline"
)

func (s *Server) handleShotsClearRejected(w http.ResponseWriter, r *http.Request) {
	topicID := r.PathValue("id")
	if !models.IsValidSafeID(topicID) {
		invalid(w)
		return
	}
	if _, err := s.opts.Store.GetTopic(r.Context(), topicID); err != nil {
		writeErr(w, http.StatusNotFound, errors.New("тему не знайдено"))
		return
	}
	lock, err := db.AcquireDaemonLock(db.StageLockPath(s.opts.LockPath, db.StageProduce))
	if err != nil {
		writeErr(w, http.StatusConflict, errors.New("триває виробництво, повторіть після завершення"))
		return
	}
	defer lock.Release()

	shots, err := s.opts.Store.ListTopicShots(r.Context(), topicID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	var pruned []db.TopicShot
	skipped := 0
	for _, sh := range shots {
		if sh.IsClean == nil || *sh.IsClean {
			continue
		}
		deleted, err := s.opts.Store.DeleteTopicShot(r.Context(), sh.ID)
		if errors.Is(err, db.ErrShotInUse) {
			skipped++
			continue
		}
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		pruned = append(pruned, deleted)
	}
	if len(pruned) > 0 {
		if err := pipeline.PruneShotFiles(context.WithoutCancel(r.Context()), s.opts.Store, s.opts.Root, pruned); err != nil {
			s.feed.add("warn", "Брак прибрано, частину файлів залишено на диску")
		}
	}
	writeJSON(w, http.StatusOK, map[string]int{"deleted": len(pruned), "skipped": skipped})
}
