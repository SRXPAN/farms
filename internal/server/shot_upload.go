package server

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"farms/internal/db"
	"farms/internal/models"
)

func (s *Server) handleShotUpload(w http.ResponseWriter, r *http.Request) {
	if sh, ok := s.takeUpload(w, r); ok {
		writeJSON(w, http.StatusCreated, sh)
	}
}

// takeUpload checks an MP4 of the author and adds it to the topic. It answers the request itself when it refuses.
func (s *Server) takeUpload(w http.ResponseWriter, r *http.Request) (sh db.TopicShot, ok bool) {

	topicID := r.PathValue("id")
	if !models.IsValidSafeID(topicID) {
		writeErr(w, http.StatusBadRequest, errors.New("некоректний ідентифікатор теми"))
		return sh, false
	}
	topic, err := s.opts.Store.GetTopic(r.Context(), topicID)
	if err != nil {
		writeErr(w, http.StatusNotFound, errors.New("тему не знайдено"))
		return sh, false
	}
	const maxBytes = 50 << 20
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes+4096)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("файл завеликий (макс. 50 МБ)"))
		return sh, false
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	file, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("оберіть MP4-файл"))
		return sh, false
	}
	defer file.Close()
	if hdr.Size > maxBytes || strings.ToLower(filepath.Ext(hdr.Filename)) != ".mp4" {
		writeErr(w, http.StatusBadRequest, errors.New("підтримуються лише файли .mp4"))
		return sh, false
	}
	head := make([]byte, 12)
	n, _ := io.ReadFull(file, head)
	if n < 8 || !bytes.Contains(head[:n], []byte("ftyp")) {
		writeErr(w, http.StatusBadRequest, errors.New("файл не схожий на коректний MP4"))
		return sh, false
	}
	lock, err := db.AcquireDaemonLock(db.StageLockPath(s.opts.LockPath, db.StageProduce))
	if err != nil {
		writeErr(w, http.StatusConflict, errors.New("дочекайтеся завершення виробництва"))
		return sh, false
	}
	defer lock.Release()
	buf := make([]byte, 10)
	if _, err = rand.Read(buf); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return sh, false
	}
	if s.partsMissing(w, nil) { // the clip would be rejected as a damaged one
		return sh, false
	}
	stem := "up_" + hex.EncodeToString(buf)
	shotsDir := filepath.Join(s.opts.Root, "data", "assets", "topics", topicID, "shots")
	if err := os.MkdirAll(shotsDir, 0o755); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return sh, false
	}
	mp4Path := filepath.Join(shotsDir, stem+".mp4")
	thumbPath := filepath.Join(shotsDir, stem+".jpg")
	dst, err := os.OpenFile(mp4Path+".part", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return sh, false
	}
	if _, err := dst.Write(head[:n]); err != nil {
		dst.Close()
		_ = os.Remove(mp4Path + ".part")
		writeErr(w, http.StatusInternalServerError, err)
		return sh, false
	}
	if _, err := io.Copy(dst, io.LimitReader(file, maxBytes)); err != nil {
		dst.Close()
		_ = os.Remove(mp4Path + ".part")
		writeErr(w, http.StatusBadRequest, errors.New("не вдалося зберегти відео"))
		return sh, false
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
		return sh, false
	}

	title := strings.TrimSpace(strings.TrimSuffix(filepath.Base(hdr.Filename), filepath.Ext(hdr.Filename)))
	if len([]rune(title)) > 80 {
		title = string([]rune(title)[:80])
	}
	sh, err = s.registerUpload(r.Context(), topic, mp4Path, thumbPath, title, "local://upload")
	if err != nil {
		for _, suffix := range []string{".mp4", ".jpg", ".first.jpg", ".last.jpg", ".part.jpg", ".first.part.jpg", ".last.part.jpg"} {
			_ = os.Remove(filepath.Join(shotsDir, stem+suffix))
		}
		if errors.Is(err, errInvalidShot) {
			writeErr(w, http.StatusUnprocessableEntity, err)
		} else if !s.partsMissing(w, err) {
			writeErr(w, http.StatusInternalServerError, errors.New("не вдалося перевірити MP4 у Scout"))
		}
		return sh, false
	}
	if err := s.ownFootage(r.Context(), r, sh.ID); err != nil {
		writeErr(w, http.StatusInternalServerError, errors.New("кадр додано, але права не збережено: підтвердьте їх у вікні кадру"))
		return sh, false
	}
	s.feed.add("info", "Завантажено власний кадр у тему "+topicID)
	return sh, true
}
