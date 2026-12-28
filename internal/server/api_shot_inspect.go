package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/runner"
	"farms/internal/toolchain"
)

type localInspection struct {
	Hints    map[string]*db.ShotTextHint `json:"hints"`
	TextHint *db.ShotTextHint            `json:"text_hint"`
	Duration int64                       `json:"duration_ms"`
	DHash    string                      `json:"dhash"`
	PHash    string                      `json:"phash"`
}

var errInvalidShot = errors.New("перевірте відеодоріжку MP4 і чорні переходи")

// Only DB-owned thumbnails or the server's own upload are accepted, never paths from the client.
// Reuse the adapter's installed, offline environment and the same Windows Job Object.
func (s *Server) inspectShots(ctx context.Context, topic string, payload map[string]any) (localInspection, error) {
	var result localInspection
	out, err := s.runLocal(ctx, models.StageIngestion, []string{"ingestion", "footage_scout"}, topic, filepath.Join(s.opts.Root, "temp", topic, "inspect"), payload)
	if err != nil || out.Result == nil || !out.Result.OK {
		if out.CoreErr == models.CoreErrInvalidMedia {
			return result, errInvalidShot
		}
		if missing := runner.IsMissingPart(err); missing != nil {
			return result, missing
		}
		return result, errors.New("не вдалося запустити перевірку кадрів")
	}
	raw, err := json.Marshal(out.Result.Data)
	if err == nil {
		err = json.Unmarshal(raw, &result)
	}
	return result, err
}

// runLocal starts an installed adapter for a request of the UI, without network access.
func (s *Server) runLocal(ctx context.Context, stage models.Stage, folder []string, job, work string, payload map[string]any) (runner.Outcome, error) {
	layout := toolchain.Resolve(s.opts.Root)
	dir := filepath.Join(append([]string{layout.Root, "adapters"}, folder...)...)
	manifest, err := runner.LoadManifest(filepath.Join(dir, "adapter.json"))
	if err != nil {
		return runner.Outcome{}, err
	}
	manifest.TimeoutSec = 100
	manifest.IdleTimeoutSec = 90
	payload["project_root"] = layout.Root
	req := models.AdapterRequest{JobID: job, Stage: stage, SchemaVersion: "1.1", Workdir: work, Payload: payload}
	executor := runner.New(nil, nil, nil, nil).WithToolchain(layout)
	env := []string{"UV_OFFLINE=1", "UV_NO_SYNC=1", "PYTHONDONTWRITEBYTECODE=1"}
	for _, kv := range toolchain.FilterAllowedEnv(os.Environ()) {
		if !strings.HasPrefix(strings.ToUpper(kv), "UV_OFFLINE=") {
			env = append(env, kv)
		}
	}
	return executor.Execute(ctx, runner.Call{
		Manifest: manifest, AdapterDir: dir, Request: req,
		Env: env,
	})
}

func (s *Server) handleScanText(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	topic := r.PathValue("id")
	if !models.IsValidSafeID(topic) {
		invalid(w)
		return
	}
	if _, err := s.opts.Store.GetTopic(ctx, topic); err != nil {
		writeErr(w, http.StatusNotFound, errors.New("тему не знайдено"))
		return
	}
	if err := toolchain.CheckPPOCR(s.opts.Root); err != nil {
		writeErr(w, http.StatusConflict, errors.New("перевірте ваги PP-OCR"))
		return
	}
	// Bound simultaneous local scans and avoid a race with upload/delete.
	lock, err := db.AcquireDaemonLock(db.StageLockPath(s.opts.LockPath, db.StageProduce))
	if err != nil {
		writeErr(w, http.StatusConflict, errors.New("дочекайтеся завершення виробництва"))
		return
	}
	defer lock.Release()
	all, err := s.opts.Store.ListTopicShots(ctx, topic)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	var body struct {
		Rescan bool `json:"rescan"`
	}
	if r.ContentLength != 0 {
		if err := decodeJSON(r, &body); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
	}
	rescan := body.Rescan || r.URL.Query().Get("rescan") == "true" || r.URL.Query().Get("rescan") == "1"
	files := map[string]string{}
	for i := len(all) - 1; i >= 0 && len(files) < 160; i-- {
		sh := all[i]
		if (rescan || sh.TextHint == nil) && strings.EqualFold(filepath.Ext(sh.ThumbPath), ".jpg") && s.available(sh.ThumbPath) {
			files[sh.ID] = sh.ThumbPath
		}
	}
	saved := 0
	if len(files) > 0 {
		batch, err := s.inspectShots(ctx, topic, map[string]any{"action": "inspect_text", "files": files})
		if err != nil && s.partsMissing(w, err) {
			return
		}
		if err != nil || len(batch.Hints) == 0 {
			writeErr(w, http.StatusUnprocessableEntity, errors.New("не вдалося перевірити прев’ю"))
			return
		}
		if rescan {
			saved, err = s.opts.Store.SaveShotTextHintsOverwrite(ctx, topic, files, batch.Hints)
		} else {
			saved, err = s.opts.Store.SaveShotTextHints(ctx, topic, files, batch.Hints)
		}
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]int{"checked": saved, "skipped": len(files) - saved})
}

func (s *Server) registerUpload(ctx context.Context, t db.Topic, video, thumb, title, source string, tags ...string) (db.TopicShot, error) {
	return s.registerPicture(ctx, t, video, thumb, title, source, tags)
}
func (s *Server) registerPicture(ctx context.Context, t db.Topic, video, thumb, title, source string, tags []string, pic ...db.Picture) (db.TopicShot, error) {
	st, err := s.opts.Store.GetStudioBrand(ctx, t.BrandID)
	if err != nil {
		return db.TopicShot{}, err
	}
	checked, err := s.inspectShots(ctx, t.ID, map[string]any{"action": "inspect_upload", "upload": video, "filter_black": st.FilterBlack})
	if err != nil {
		return db.TopicShot{}, err
	}
	d, p := db.NormalizeHashHex(checked.DHash), db.NormalizeHashHex(checked.PHash)
	if checked.Duration <= 0 || d == "" || p == "" || !s.available(thumb) {
		return db.TopicShot{}, errInvalidShot
	}
	return s.opts.Store.InsertUploadedTopicShot(ctx, db.TopicShot{
		TopicID: t.ID, SourceURL: source, SourceTitle: title,
		FilePath: video, ThumbPath: thumb, DurationMs: checked.Duration, DHash: d, PHash: p, TextHint: checked.TextHint,
		VisualTags: append([]string{"uploaded"}, tags...), SHA256: db.FileSHA256(video),
	}, time.Now(), pic...)
}
