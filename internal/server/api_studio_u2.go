package server

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/pipeline"
)

func (s *Server) studioU2Routes() {
	s.mux.HandleFunc("POST /api/sources/retry-failed", s.handleSourcesRetryFailed)
	s.mux.HandleFunc("POST /api/sources/clear-failed", s.handleSourcesClearFailed)
	s.mux.HandleFunc("POST /api/shots/{id}/pin", s.handleShotPin)
	s.mux.HandleFunc("POST /api/topics/{id}/shots/upload", s.handleShotUpload)
	s.mux.HandleFunc("POST /api/topics/{id}/shots/clear-rejected", s.handleShotsClearRejected)
	s.mux.HandleFunc("POST /api/topics/{id}/shots/bulk", s.handleShotsBulk)
	s.mux.HandleFunc("POST /api/topics/{id}/text-scan", s.handleScanText)
	s.mux.HandleFunc("POST /api/studio/stocks/key", s.handleStocksKeySave)
	s.mux.HandleFunc("GET /api/studio/blacklist", s.handleStudioBlacklist)
	s.mux.HandleFunc("GET /api/studio/script/nearest", s.handleStudioScriptNearest)
	s.mux.HandleFunc("PUT /api/studio/script/scene", s.handleScriptSceneEdit)
}

type nearestTopicView struct {
	Title         string `json:"title"`
	SimilarityPct int    `json:"similarity_pct"`
	Method        string `json:"method"`
}

func (s *Server) nearestTopicForScript(r *http.Request, brandID, topicID, variantID, title, hook string) (*nearestTopicView, error) {
	ctx := r.Context()
	if strings.TrimSpace(title) == "" && strings.TrimSpace(hook) == "" {
		return nil, nil
	}
	var used []db.TopicAngle
	if topicID != "" {
		angles, err := s.opts.Store.ListTopicAngles(ctx, topicID)
		if err != nil {
			return nil, err
		}
		used = angles
	} else {
		topics, err := s.opts.Store.ListTopics(ctx)
		if err != nil {
			return nil, err
		}
		for _, t := range topics {
			if brandID != "" && t.BrandID != brandID {
				continue
			}
			angles, err := s.opts.Store.ListTopicAngles(ctx, t.ID)
			if err != nil {
				return nil, err
			}
			used = append(used, angles...)
		}
	}
	filtered := make([]db.TopicAngle, 0, len(used))
	for _, a := range used {
		if variantID != "" && a.VariantID == variantID {
			continue
		}
		filtered = append(filtered, a)
	}
	// The candidate is the variant's own angle, so both sides come from one model. A retitled draft has
	// no current vector and is compared by words.
	var candVec []float32
	usedVecs, err := pipeline.AngleVectors(ctx, s.opts.Store, brandID, used)
	if err != nil {
		usedVecs = nil
	}
	for _, a := range used {
		if variantID != "" && a.VariantID == variantID && strings.EqualFold(strings.TrimSpace(a.AngleTitle), strings.TrimSpace(title)) {
			candVec = usedVecs[a.ID]
		}
	}
	match := pipeline.FindNearestAngle(title, hook, filtered, candVec, usedVecs, pipeline.SemanticOpts{AllowReplication: false})
	if match == nil || match.SimilarityPct() <= 0 {
		return nil, nil
	}
	return &nearestTopicView{
		Title:         match.Title,
		SimilarityPct: match.SimilarityPct(),
		Method:        match.Method,
	}, nil
}

func (s *Server) handleStudioScriptNearest(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	brandID := strings.TrimSpace(q.Get("brand"))
	topicID := strings.TrimSpace(q.Get("topic"))
	variantID := strings.TrimSpace(q.Get("variant"))
	if (brandID != "" && !models.IsValidSafeID(brandID)) ||
		(topicID != "" && !models.IsValidSafeID(topicID)) ||
		(variantID != "" && !models.IsValidSafeID(variantID)) {
		invalid(w)
		return
	}
	title := strings.TrimSpace(q.Get("title"))
	hook := strings.TrimSpace(q.Get("hook"))
	if title == "" && hook == "" && variantID != "" {
		if v, err := s.opts.Store.GetVariantView(r.Context(), variantID); err == nil {
			var raw struct {
				Angle string `json:"angle_title"`
				Hook  string `json:"hook_text"`
			}
			_ = json.Unmarshal([]byte(v.ScriptJSON), &raw)
			title, hook = strings.TrimSpace(raw.Angle), strings.TrimSpace(raw.Hook)
			if brandID == "" {
				brandID = v.BrandID
			}
		}
	}
	nearest, err := s.nearestTopicForScript(r, brandID, topicID, variantID, title, hook)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"nearest_topic": nearest})
}

// sourceIDs reads the IDs the studio shows; bulk actions never reach rows outside the list.
func sourceIDs(r *http.Request) ([]string, error) {
	var body struct {
		IDs []string `json:"ids"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return nil, err
	}
	if len(body.IDs) > 1000 {
		return nil, errors.New("забагато відео за раз")
	}
	return body.IDs, nil
}

func (s *Server) handleSourcesRetryFailed(w http.ResponseWriter, r *http.Request) {
	ids, err := sourceIDs(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	n, err := s.opts.Store.RetryFailedSources(r.Context(), ids, time.Now())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	s.feed.add("info", "Повернуто в чергу збійних відео: "+strconv.FormatInt(n, 10))
	writeJSON(w, http.StatusOK, map[string]int64{"retried": n})
}

func (s *Server) handleSourcesClearFailed(w http.ResponseWriter, r *http.Request) {
	ids, err := sourceIDs(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	n, err := s.opts.Store.DeleteFailedSources(r.Context(), ids)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	s.feed.add("info", "Прибрано збійних відео: "+strconv.FormatInt(n, 10))
	writeJSON(w, http.StatusOK, map[string]int64{"deleted": n})
}

func (s *Server) handleShotPin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Pinned bool `json:"pinned"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := s.opts.Store.PinTopicShot(r.Context(), r.PathValue("id"), body.Pinned); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"pinned": body.Pinned})
}

func (s *Server) handleShotUpload(w http.ResponseWriter, r *http.Request) {
	topicID := r.PathValue("id")
	if !models.IsValidSafeID(topicID) {
		writeErr(w, http.StatusBadRequest, errors.New("некоректний ідентифікатор теми"))
		return
	}
	topic, err := s.opts.Store.GetTopic(r.Context(), topicID)
	if err != nil {
		writeErr(w, http.StatusNotFound, errors.New("тему не знайдено"))
		return
	}
	const maxBytes = 50 << 20
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes+4096)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("файл завеликий (макс. 50 МБ)"))
		return
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	file, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("оберіть MP4-файл"))
		return
	}
	defer file.Close()
	if hdr.Size > maxBytes || strings.ToLower(filepath.Ext(hdr.Filename)) != ".mp4" {
		writeErr(w, http.StatusBadRequest, errors.New("підтримуються лише файли .mp4"))
		return
	}
	head := make([]byte, 12)
	n, _ := io.ReadFull(file, head)
	if n < 8 || !bytes.Contains(head[:n], []byte("ftyp")) {
		writeErr(w, http.StatusBadRequest, errors.New("файл не схожий на коректний MP4"))
		return
	}
	lock, err := db.AcquireDaemonLock(db.StageLockPath(s.opts.LockPath, db.StageProduce))
	if err != nil {
		writeErr(w, http.StatusConflict, errors.New("дочекайтеся завершення виробництва"))
		return
	}
	defer lock.Release()
	buf := make([]byte, 10)
	if _, err = rand.Read(buf); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	stem := "up_" + hex.EncodeToString(buf)
	shotsDir := filepath.Join(s.opts.Root, "data", "assets", "topics", topicID, "shots")
	if err := os.MkdirAll(shotsDir, 0o755); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	mp4Path := filepath.Join(shotsDir, stem+".mp4")
	thumbPath := filepath.Join(shotsDir, stem+".jpg")
	dst, err := os.OpenFile(mp4Path+".part", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if _, err := dst.Write(head[:n]); err != nil {
		dst.Close()
		_ = os.Remove(mp4Path + ".part")
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if _, err := io.Copy(dst, io.LimitReader(file, maxBytes)); err != nil {
		dst.Close()
		_ = os.Remove(mp4Path + ".part")
		writeErr(w, http.StatusBadRequest, errors.New("не вдалося зберегти відео"))
		return
	}
	if err = dst.Sync(); err != nil {
		_ = dst.Close()
	} else {
		err = dst.Close()
	}
	if err == nil {
		err = os.Rename(mp4Path+".part", mp4Path)
	}
	if err != nil {
		_ = os.Remove(mp4Path + ".part")
		writeErr(w, http.StatusInternalServerError, err)
		return
	}

	title := strings.TrimSpace(strings.TrimSuffix(filepath.Base(hdr.Filename), filepath.Ext(hdr.Filename)))
	if len([]rune(title)) > 80 {
		title = string([]rune(title)[:80])
	}
	sh, err := s.registerUpload(r.Context(), topic, mp4Path, thumbPath, title)
	if err != nil {
		for _, suffix := range []string{".mp4", ".jpg", ".first.jpg", ".last.jpg", ".part.jpg", ".first.part.jpg", ".last.part.jpg"} {
			_ = os.Remove(filepath.Join(shotsDir, stem+suffix))
		}
		if errors.Is(err, errInvalidShot) {
			writeErr(w, http.StatusUnprocessableEntity, err)
		} else {
			writeErr(w, http.StatusInternalServerError, errors.New("не вдалося перевірити MP4 у Scout"))
		}
		return
	}
	s.feed.add("info", "Завантажено власний кадр у тему "+topicID)
	writeJSON(w, http.StatusCreated, sh)
}

func (s *Server) handleStudioBlacklist(w http.ResponseWriter, r *http.Request) {
	lang := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("lang")))
	lang = strings.SplitN(strings.ReplaceAll(lang, "_", "-"), "-", 2)[0]
	switch lang {
	case "en", "uk", "pl", "es", "de", "fr":
	default:
		lang = "en"
	}
	var terms []string
	if raw, err := os.ReadFile(filepath.Join(s.opts.Root, "config", "blacklist", lang+".json")); err == nil {
		var wrapped struct {
			Replacements map[string]string `json:"replacements"`
		}
		var m map[string]string
		switch {
		case json.Unmarshal(raw, &wrapped) == nil && len(wrapped.Replacements) > 0:
			for k := range wrapped.Replacements {
				terms = append(terms, k)
			}
		case json.Unmarshal(raw, &m) == nil:
			for k := range m {
				terms = append(terms, k)
			}
		default:
			_ = json.Unmarshal(raw, &terms)
		}
	}
	var refusals []string
	if raw, err := os.ReadFile(filepath.Join(s.opts.Root, "config", "sanity", "refusals_"+lang+".txt")); err == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			if t := strings.TrimSpace(line); t != "" && !strings.HasPrefix(t, "#") {
				refusals = append(refusals, t)
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"lang": lang, "blacklist": nonNil(terms), "refusals": nonNil(refusals)})
}

func (s *Server) handleScriptSceneEdit(w http.ResponseWriter, r *http.Request) {
	var body struct {
		VariantID string `json:"variant_id"`
		SceneIdx  *int   `json:"scene_idx"`
		Revision  string `json:"revision"`
		Narration string `json:"narration"`
		ShotID    string `json:"shot_id"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	ctx := r.Context()
	if !models.IsValidSafeID(body.VariantID) || body.SceneIdx == nil || *body.SceneIdx < 0 ||
		(strings.TrimSpace(body.Narration) == "" && body.ShotID == "") || len([]rune(body.Narration)) > 600 {
		invalid(w)
		return
	}
	editor, err := pipeline.OpenStory(ctx, s.opts.Store, body.VariantID)
	if err != nil || body.Revision != editor.Edit.Revision {
		writeErr(w, http.StatusConflict, errors.New("оновіть кадрівку, варіант змінився або вже запланований"))
		return
	}
	edit := editor.Edit
	if *body.SceneIdx >= len(edit.Scenes) {
		invalid(w)
		return
	}
	scene := &edit.Scenes[*body.SceneIdx]
	if (body.Narration == "" || strings.TrimSpace(body.Narration) == strings.TrimSpace(scene.Narration)) &&
		(body.ShotID == "" || body.ShotID == scene.ShotID) {
		writeJSON(w, http.StatusOK, map[string]any{"variant_id": body.VariantID, "scene_idx": body.SceneIdx, "changed": false})
		return
	}
	if body.Narration != "" {
		scene.Narration = body.Narration
	}
	if body.ShotID != "" {
		scene.ShotID = body.ShotID
	}
	plan, err := editor.Prepare(s.opts.Root, edit)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err = plan.SaveDraft(ctx, s.opts.Store, time.Now()); err != nil {
		writeErr(w, http.StatusConflict, errors.New("кадрівка або доступні шоти змінилися"))
		return
	}
	s.feed.add("info", "Оновлено сцену у варіанті "+body.VariantID)
	writeJSON(w, http.StatusOK, map[string]any{"variant_id": body.VariantID, "scene_idx": body.SceneIdx, "changed": true})
}
