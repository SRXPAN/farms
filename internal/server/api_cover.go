package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image/jpeg"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"farms/internal/db"
	"farms/internal/models"
)

func (s *Server) coverRoutes() {
	s.mux.HandleFunc("POST /api/variants/{id}/cover-export", s.handleCoverExport)
	s.mux.HandleFunc("POST /api/variants/{id}/cover-revert", s.handleCoverRevert)
}

const (
	coverPrev = "cover-prev-" // kept beside the versions of the video: cover-prev-{time}.jpg
	coverNone = ".none"       // instead of .jpg when the video had no cover at all
)

var (
	coverMu      sync.Mutex // the file, its kept copy and the row change together
	errNoCover   = errors.New("попередньої обкладинки немає")
	errNoVideo   = errors.New("спершу зробіть відео, тоді додайте обкладинку")
	errCoverKept = errors.New("не вдалося зберегти теперішню обкладинку, тому нічого не змінено. Перевірте місце на диску")
)

// coverFile is where the cover of the video is or will be, and the present picture, nil when there is none.
func (s *Server) coverFile(ctx context.Context, v db.VariantView) (string, []byte, error) {
	path := s.mediaPath(ctx, v, deref(v.CoverPath), "cover.jpg")
	if s.available(path) {
		full, err := s.safeProjectPath(path)
		if err != nil {
			return "", nil, err
		}
		now, err := os.ReadFile(full)
		return path, now, err
	}
	video := s.mediaPath(ctx, v, deref(v.VideoPath), "video.mp4")
	if !s.available(video) {
		return "", nil, errNoVideo
	}
	return filepath.Join(filepath.Dir(video), "cover.jpg"), nil, nil
}

// putCover gives the video this picture, nil takes the cover away. What was there is kept first, so a failure
// leaves the video as it was.
func (s *Server) putCover(ctx context.Context, v db.VariantView, raw []byte) error {
	path, before, err := s.coverFile(ctx, v)
	if err != nil {
		return err
	}
	dir := filepath.Join(s.opts.Root, "data", "revisions", v.ID)
	stamp := time.Now().UnixNano()
	if last := lastCover(dir); last != "" { // two quick changes may see the same clock
		if n, err := strconv.ParseInt(strings.TrimSuffix(strings.TrimPrefix(last, coverPrev), filepath.Ext(last)), 10, 64); err == nil {
			stamp = max(stamp, n+1)
		}
	}
	kept := filepath.Join(dir, fmt.Sprintf("%s%d", coverPrev, stamp))
	if before == nil {
		kept += coverNone
	} else {
		kept += ".jpg"
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return errors.Join(errCoverKept, err)
	}
	if err := writeBytesExclusive(kept, before); err != nil {
		return errors.Join(errCoverKept, err)
	}
	full, target := path, path
	if !filepath.IsAbs(full) {
		full = filepath.Join(s.opts.Root, full)
	}
	if raw == nil {
		target = ""
	}
	if err := writeCover(full, raw); err != nil {
		return errors.Join(err, os.Remove(kept))
	}
	if raw != nil && before != nil {
		return nil // the same file with a new picture
	}
	if err := s.opts.Store.SetCover(ctx, v, target); err != nil {
		return errors.Join(err, writeCover(full, before), os.Remove(kept))
	}
	return nil
}

// lastCover names the newest kept cover, empty when there is none.
func lastCover(dir string) (latest string) {
	entries, _ := os.ReadDir(dir) // no folder means no kept cover
	for _, e := range entries {   // the names carry the time and sort by it
		if strings.HasPrefix(e.Name(), coverPrev) && (strings.HasSuffix(e.Name(), ".jpg") || strings.HasSuffix(e.Name(), coverNone)) && e.Name() > latest {
			latest = e.Name()
		}
	}
	return latest
}

// writeCover replaces the file at once: a reader sees the old picture or the new one.
func writeCover(path string, raw []byte) error {
	if raw == nil {
		if err := os.Remove(path); !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := os.WriteFile(path+".part", raw, 0o600); err != nil {
		return errors.Join(err, os.Remove(path+".part"))
	}
	if err := os.Rename(path+".part", path); err != nil {
		return errors.Join(err, os.Remove(path+".part"))
	}
	return nil
}

func coverFailed(w http.ResponseWriter, id string, err error) {
	for _, known := range []error{errNoCover, errNoVideo, errCoverKept} {
		if errors.Is(err, known) {
			writeErr(w, http.StatusConflict, known)
			return
		}
	}
	if errors.Is(err, db.ErrCoverChanged) {
		writeErr(w, http.StatusConflict, errors.New("відео щойно змінилося, відкрийте студію обкладинки ще раз"))
		return
	}
	slog.Warn("обкладинку не змінено", "variant_id", id, "err", err)
	writeErr(w, http.StatusInternalServerError, errors.New("не вдалося змінити обкладинку, у відео лишилася попередня"))
}

// packedCover tells about a package that already carries its own copy of the cover.
func (s *Server) packedCover(ctx context.Context, id string) string {
	posts, err := s.opts.Store.LivePosts(ctx, []string{id})
	if err != nil {
		return ""
	}
	for _, p := range posts[id] {
		if p.Status == "EXPORTED" || p.Status == "PUBLISHED" || p.Status == "DRAFT_UPLOADED" {
			return "Уже підготовлені дописи лишилися з попередньою обкладинкою"
		}
	}
	return ""
}

// handleCoverExport either gives the video its new cover or saves the picture as a separate JPG that replaces
// nothing (UX8). One never depends on the other.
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
	if body.Apply { // the video is read after the wait: another version may have come back meanwhile
		coverMu.Lock()
		defer coverMu.Unlock()
	}
	v, err := s.opts.Store.GetVariantView(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, errors.New("відео не знайдено"))
		return
	}
	if body.Apply {
		if err := s.putCover(r.Context(), v, raw); err != nil {
			coverFailed(w, id, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"applied": true, "bytes": len(raw), "note": s.packedCover(r.Context(), id)})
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
	writeJSON(w, http.StatusOK, map[string]any{"saved": saved, "bytes": len(raw), "applied": false})
}

// handleCoverRevert swaps the cover with the one before it. The one taken away is kept, so it can come back.
func (s *Server) handleCoverRevert(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !models.IsValidSafeID(id) {
		invalid(w)
		return
	}
	coverMu.Lock()
	defer coverMu.Unlock()
	v, err := s.opts.Store.GetVariantView(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, errors.New("відео не знайдено"))
		return
	}
	dir := filepath.Join(s.opts.Root, "data", "revisions", id)
	latest := lastCover(dir)
	if latest == "" {
		coverFailed(w, id, errNoCover)
		return
	}
	var prev []byte
	if !strings.HasSuffix(latest, coverNone) {
		if prev, err = os.ReadFile(filepath.Join(dir, latest)); err != nil {
			coverFailed(w, id, err)
			return
		}
	}
	if err := s.putCover(r.Context(), v, prev); err != nil {
		coverFailed(w, id, err)
		return
	}
	_ = os.Remove(filepath.Join(dir, latest)) // it is the present cover now
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "has_cover": prev != nil, "note": s.packedCover(r.Context(), id)})
}
