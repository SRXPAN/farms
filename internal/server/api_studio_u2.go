package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/pipeline"
	"farms/internal/toolchain"
)

func (s *Server) studioU2Routes() {
	s.mux.HandleFunc("POST /api/sources/retry-failed", s.handleSourcesRetryFailed)
	s.mux.HandleFunc("POST /api/sources/clear-failed", s.handleSourcesClearFailed)
	s.mux.HandleFunc("POST /api/shots/{id}/pin", s.handleShotPin)
	s.mux.HandleFunc("POST /api/topics/{id}/shots/upload", s.handleShotUpload)
	s.mux.HandleFunc("GET /api/studio/blacklist", s.handleStudioBlacklist)
	s.mux.HandleFunc("PUT /api/studio/script/scene", s.handleScriptSceneEdit)
}

func (s *Server) handleSourcesRetryFailed(w http.ResponseWriter, r *http.Request) {
	n, err := s.opts.Store.RetryFailedSources(r.Context(), time.Now())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	s.feed.add("info", "Повернуто в чергу збійних відео: "+strconv.FormatInt(n, 10))
	writeJSON(w, http.StatusOK, map[string]int64{"retried": n})
}

func (s *Server) handleSourcesClearFailed(w http.ResponseWriter, r *http.Request) {
	n, err := s.opts.Store.DeleteFailedSources(r.Context())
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
	if _, err := s.opts.Store.GetTopic(r.Context(), topicID); err != nil {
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
	if strings.ToLower(filepath.Ext(hdr.Filename)) != ".mp4" {
		writeErr(w, http.StatusBadRequest, errors.New("підтримуються лише файли .mp4"))
		return
	}
	head := make([]byte, 12)
	n, _ := io.ReadFull(file, head)
	if n < 8 || !bytes.Contains(head[:n], []byte("ftyp")) {
		writeErr(w, http.StatusBadRequest, errors.New("файл не схожий на коректний MP4"))
		return
	}
	buf := make([]byte, 6)
	_, _ = rand.Read(buf)
	stem := "up_" + hex.EncodeToString(buf)
	shotsDir := filepath.Join(s.opts.Root, "data", "assets", "topics", topicID, "shots")
	if err := os.MkdirAll(shotsDir, 0o755); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	mp4Path := filepath.Join(shotsDir, stem+".mp4")
	thumbPath := filepath.Join(shotsDir, stem+".jpg")
	dst, err := os.Create(mp4Path + ".part")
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
	_ = dst.Close()
	if err := os.Rename(mp4Path+".part", mp4Path); err != nil {
		_ = os.Remove(mp4Path + ".part")
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	durMs := s.probeUploadDuration(r.Context(), mp4Path)
	s.extractUploadThumb(r.Context(), mp4Path, thumbPath)
	if durMs <= 0 {
		durMs = 3000
	}
	title := strings.TrimSpace(strings.TrimSuffix(filepath.Base(hdr.Filename), filepath.Ext(hdr.Filename)))
	if len([]rune(title)) > 80 {
		title = string([]rune(title)[:80])
	}
	if !s.available(thumbPath) {
		thumbPath = ""
	}
	sh, err := s.opts.Store.InsertUploadedTopicShot(r.Context(), db.TopicShot{
		TopicID: topicID, SourceURL: "local://upload", SourceTitle: title,
		FilePath: mp4Path, ThumbPath: thumbPath, DurationMs: durMs, VisualTags: []string{"uploaded"},
	}, time.Now())
	if err != nil {
		_ = os.Remove(mp4Path)
		if thumbPath != "" {
			_ = os.Remove(thumbPath)
		}
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.feed.add("info", "Завантажено власний кадр у тему "+topicID)
	writeJSON(w, http.StatusCreated, sh)
}

func (s *Server) probeUploadDuration(ctx context.Context, path string) int64 {
	layout := toolchain.Resolve(s.opts.Root)
	bin, _, err := layout.LookPath("ffprobe")
	if err != nil {
		return 0
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-v", "error", "-show_entries", "format=duration", "-of", "default=noprint_wrappers=1:nokey=1", path)
	cmd.Env = layout.Env(nil)
	raw, err := cmd.Output()
	if err != nil {
		return 0
	}
	sec, err := strconv.ParseFloat(strings.TrimSpace(string(raw)), 64)
	if err != nil || sec <= 0 {
		return 0
	}
	return int64(sec * 1000)
}

func (s *Server) extractUploadThumb(ctx context.Context, mp4Path, thumbPath string) {
	layout := toolchain.Resolve(s.opts.Root)
	bin, _, err := layout.LookPath("ffmpeg")
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-nostdin", "-y", "-v", "error", "-ss", "0.5", "-i", mp4Path, "-frames:v", "1", "-q:v", "4", thumbPath)
	cmd.Env = layout.Env(nil)
	_ = cmd.Run()
}

func (s *Server) handleStudioBlacklist(w http.ResponseWriter, r *http.Request) {
	lang := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("lang")))
	lang = strings.SplitN(strings.ReplaceAll(lang, "_", "-"), "-", 2)[0]
	switch lang {
	case "en", "uk", "pl", "es", "de":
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
	writeJSON(w, http.StatusOK, map[string]any{"variant_id": body.VariantID, "scene_idx": body.SceneIdx})
}
