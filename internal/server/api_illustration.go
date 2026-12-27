package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"farms/internal/db"
	"farms/internal/rights"
	"farms/internal/toolchain"
)

const maxPicture = 20 << 20

// handleIllustration takes one ready picture of the owner. The basis for its use is asked before the file is
// kept, and in a video the picture is always called an illustration.
func (s *Server) handleIllustration(w http.ResponseWriter, r *http.Request) {
	topic, err := s.opts.Store.GetTopic(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, errors.New("тему не знайдено"))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxPicture+4096)
	if err := r.ParseMultipartForm(4 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("файл завеликий (макс. 20 МБ)"))
		return
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	known, err := s.opts.Store.BrandPlatforms(r.Context(), topic.BrandID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	grant := rights.Grant{Kind: r.FormValue("kind"), Proof: strings.TrimSpace(r.FormValue("proof"))}
	if err := grant.Check(known); err != nil || grant.Kind == rights.Denied {
		if err == nil {
			err = errors.New("оберіть підставу використання")
		}
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("оберіть зображення"))
		return
	}
	defer file.Close()
	raw, err := io.ReadAll(file)
	ext := strings.ToLower(filepath.Ext(hdr.Filename))
	if err != nil || !slices.Contains([]string{".png", ".jpg", ".jpeg", ".webp"}, ext) || !strings.HasPrefix(http.DetectContentType(raw), "image/") {
		writeErr(w, http.StatusBadRequest, errors.New("підтримуються зображення PNG, JPG і WebP"))
		return
	}
	lock, err := db.AcquireDaemonLock(db.StageLockPath(s.opts.LockPath, db.StageProduce))
	if err != nil {
		writeErr(w, http.StatusConflict, errors.New("дочекайтеся завершення виробництва"))
		return
	}
	defer lock.Release()
	sh, err := s.keepIllustration(r.Context(), topic, raw, ext, strings.TrimSuffix(filepath.Base(hdr.Filename), filepath.Ext(hdr.Filename)), grant)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err)
		return
	}
	s.feed.add("info", "Додано власну ілюстрацію в тему "+topic.ID)
	writeJSON(w, http.StatusCreated, sh)
}

// keepIllustration turns the picture into a silent clip, so every later step treats it like any other shot.
func (s *Server) keepIllustration(ctx context.Context, t db.Topic, raw []byte, ext, title string, grant rights.Grant, pics ...db.Picture) (sh db.TopicShot, err error) {
	buf := make([]byte, 10)
	if _, err = rand.Read(buf); err != nil {
		return sh, err
	}
	dir := filepath.Join(s.opts.Root, "data", "assets", "topics", t.ID, "shots")
	if err = os.MkdirAll(dir, 0o755); err != nil {
		return sh, err
	}
	stem := filepath.Join(dir, "up_"+hex.EncodeToString(buf))
	source, clip := stem+".source"+ext, stem+".mp4"
	defer os.Remove(source)
	defer func() {
		if err != nil {
			for _, suffix := range []string{".mp4", ".part.mp4", ".jpg", ".first.jpg", ".last.jpg", ".part.jpg", ".first.part.jpg", ".last.part.jpg"} {
				_ = os.Remove(stem + suffix)
			}
		}
	}()
	if err = os.WriteFile(source, raw, 0o600); err != nil {
		return sh, err
	}
	layout := toolchain.Resolve(s.opts.Root)
	bin, _, err := layout.LookPath("ffmpeg")
	if err != nil {
		return sh, errors.New("FFmpeg не знайдено")
	}
	ctx2, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	// Transparent parts get a neutral surface, long sides are bounded. The movement comes from the camera.
	cmd := exec.CommandContext(ctx2, bin, "-nostdin", "-v", "error", "-y", "-loop", "1", "-t", "12", "-i", source, "-f", "lavfi", "-i", "color=c=0x1c1c21:s=16x16:r=30",
		"-filter_complex", "[0:v]fps=30,scale='min(1920,iw)':'min(1920,ih)':force_original_aspect_ratio=decrease:force_divisible_by=2,format=rgba[p];"+
			"[1:v][p]scale2ref[b][q];[b][q]overlay=shortest=1,setsar=1,format=yuv420p[v]",
		"-map", "[v]", "-an", "-c:v", "libx264", "-preset", "veryfast", "-crf", "18", "-t", "12", "-movflags", "+faststart", stem+".part.mp4")
	cmd.Env = layout.Env(nil)
	if cmd.Run() != nil {
		return sh, errors.New("зображення не читається")
	}
	if err = os.Rename(stem+".part.mp4", clip); err != nil {
		return sh, err
	}
	if title = strings.TrimSpace(title); len([]rune(title)) > 80 {
		title = string([]rune(title)[:80])
	}
	tags := []string{"illustration"}
	if len(pics) > 0 {
		tags = append(tags, pics[0].Tags...)
	}
	if sh, err = s.registerPicture(ctx, t, clip, stem+".jpg", title, db.IllustrationSource, tags, pics...); err != nil {
		return sh, errors.New("зображення не пройшло перевірку: " + err.Error())
	}
	if len(pics) > 0 {
		return sh, nil
	}
	if err := s.opts.Store.SetFootageGrant(ctx, sh.ID, &grant, time.Now()); err != nil {
		return sh, nil // the picture stays unusable until its rights are confirmed in the window of the shot
	}
	return sh, nil
}
