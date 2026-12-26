package server

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/pipeline"
)

// handleShotsBulk applies one action of the gallery to the selected shots of a topic. The batch is
// one transaction: a stale list changes nothing. Deleting keeps the shots of a draft or a montage.
func (s *Server) handleShotsBulk(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Action  string   `json:"action"`
		ShotIDs []string `json:"shot_ids"`
	}
	topic := r.PathValue("id")
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	slices.Sort(body.ShotIDs)
	ids := slices.Compact(body.ShotIDs)
	if !models.IsValidSafeID(topic) || len(ids) == 0 || len(ids) > maxWall ||
		slices.ContainsFunc(ids, func(id string) bool { return !models.IsValidSafeID(id) }) {
		invalid(w)
		return
	}
	reply := func(done int, busy []string, err error) {
		switch {
		case errors.Is(err, db.ErrShotForeign):
			writeErr(w, http.StatusConflict, err)
		case err != nil:
			writeErr(w, http.StatusInternalServerError, err)
		default:
			writeJSON(w, http.StatusOK, map[string]any{"action": body.Action, "done": done, "skipped": nonNil(busy)})
		}
	}
	switch body.Action {
	case "accept", "reject":
		reply(len(ids), nil, s.opts.Store.MarkTopicShots(r.Context(), topic, ids, body.Action == "accept"))
	case "delete":
		// The same process lock as the search and the montage, including the prune after the commit.
		lock, err := db.AcquireDaemonLock(db.StageLockPath(s.opts.LockPath, db.StageProduce))
		if err != nil {
			writeErr(w, http.StatusConflict, errors.New("триває виробництво, повторіть після завершення"))
			return
		}
		defer lock.Release()
		gone, busy, err := s.opts.Store.DeleteTopicShots(r.Context(), topic, ids)
		if err == nil {
			if pErr := pipeline.PruneShotFiles(context.WithoutCancel(r.Context()), s.opts.Store, s.opts.Root, gone); pErr != nil {
				s.feed.add("warn", "Кадри прибрано, частину файлів залишено на диску")
			}
		}
		reply(len(gone), busy, err)
	default:
		invalid(w)
	}
}
