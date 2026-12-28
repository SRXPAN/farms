package server

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"farms/internal/diskguard"
)

// videosFolder is where a person looks for videos first.
func videosFolder() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Videos", "Frankenstein")
}

func (s *Server) fileSize(path string) int64 {
	full, err := s.safeProjectPath(path)
	if err != nil {
		return 0
	}
	st, err := os.Stat(full)
	if err != nil || !st.Mode().IsRegular() {
		return 0
	}
	return st.Size()
}

// handleFirstRunFolder opens the window of the system: the page never sends a path of its own.
func (s *Server) handleFirstRunFolder(w http.ResponseWriter, r *http.Request) {
	d, err := s.firstRunDoc(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	start := d.Folder
	if start == "" {
		start = videosFolder()
	}
	folder, err := s.desk.pick(r.Context(), pickAsk{Kind: "folder", Title: "Куди зберігати відео", Start: start})
	if err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	if folder != "" {
		if _, err = s.firstRunChange(context.WithoutCancel(r.Context()), func(d *firstRunDoc) error { d.Folder = folder; return nil }); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
	}
	s.firstRunReply(w, r, http.StatusOK)
}

// handleFirstRunSave copies the finished video out of the farm. It neither approves nor publishes anything.
func (s *Server) handleFirstRunSave(w http.ResponseWriter, r *http.Request) {
	_, err := s.firstRunChange(r.Context(), func(d *firstRunDoc) error {
		v := s.firstRunVideo(r.Context(), *d)
		if v == nil || v.State != "ready" {
			return errors.New("відео ще не готове")
		}
		saved, err := s.firstRunCopy(r.Context(), *d)
		if err != nil {
			return err
		}
		d.Saved, d.SavedOf, d.Done = saved, d.Variant, true
		return nil
	})
	if err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	s.feed.add("info", "Відео збережено на диск")
	s.firstRunReply(w, r, http.StatusOK)
}

func (s *Server) handleFirstRunShow(w http.ResponseWriter, r *http.Request) {
	d, err := s.firstRunDoc(r.Context())
	if err != nil || d.Saved == "" {
		writeErr(w, http.StatusConflict, errors.New("відео ще не збережено"))
		return
	}
	if _, err := os.Stat(d.Saved); err != nil {
		writeErr(w, http.StatusNotFound, errors.New("файла вже немає на цьому місці, збережіть його ще раз"))
		return
	}
	s.desk.reveal(d.Saved)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) firstRunCopy(ctx context.Context, d firstRunDoc) (string, error) {
	v, err := s.opts.Store.GetVariantView(ctx, d.Variant)
	if err != nil {
		return "", err
	}
	video, err := s.safeProjectPath(s.mediaPath(ctx, v, deref(v.VideoPath), "video.mp4"))
	if err != nil {
		return "", errors.New("файл відео зник із диска, створіть його ще раз")
	}
	folder := d.Folder
	if folder == "" {
		folder = videosFolder()
	}
	if folder == "" {
		return "", errors.New("виберіть папку для відео")
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return "", errors.New("не вдалося відкрити папку «" + folder + "». Виберіть іншу")
	}
	if free, err := diskguard.FreeBytes(folder); err == nil && int64(free) < s.fileSize(video)+(16<<20) {
		return "", errors.New("на диску мало місця для відео. Звільніть місце або виберіть іншу папку")
	}
	sum, err := fileSum(video)
	if err != nil {
		return "", errors.New("не вдалося прочитати готове відео")
	}
	base := safeFileName(d.Title)
	target := ""
	for n := 1; ; n++ { // a file of the person is never overwritten
		name := base
		if n > 1 {
			name = fmt.Sprintf("%s (%d)", base, n)
		}
		target = filepath.Join(folder, name+".mp4")
		if _, err := os.Lstat(target); errors.Is(err, os.ErrNotExist) {
			break
		}
		if have, err := fileSum(target); err == nil && have == sum {
			return target, nil // the same video is already here
		}
		if n >= 200 {
			return "", errors.New("у папці вже багато файлів із такою назвою, виберіть іншу")
		}
	}
	if err := copyOut(video, target, sum); err != nil {
		return "", errors.New("не вдалося записати файл у «" + folder + "». Перевірте місце й доступ або виберіть іншу папку")
	}
	// The companions are useful, but the video is already safe without them.
	stem := strings.TrimSuffix(target, ".mp4")
	if srt := s.subtitles(ctx, v, "srt"); srt != "" {
		_ = os.WriteFile(stem+".srt", []byte(srt), 0o644)
	}
	if cover, err := s.safeProjectPath(s.mediaPath(ctx, v, deref(v.CoverPath), "cover.jpg")); err == nil {
		if sum, err := fileSum(cover); err == nil {
			_ = copyOut(cover, stem+".jpg", sum)
		}
	}
	var sc struct {
		Caption string `json:"caption_text"`
	}
	if json.Unmarshal([]byte(v.ScriptJSON), &sc) == nil && sc.Caption != "" {
		_ = os.WriteFile(stem+".txt", []byte(sc.Caption+"\r\n"), 0o644)
	}
	return target, nil
}

// copyOut writes beside the target, compares every byte and only then gives the file its name.
func copyOut(from, to, sum string) error {
	src, err := os.Open(from)
	if err != nil {
		return err
	}
	defer src.Close()
	part := to + ".part"
	dst, err := os.Create(part)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, src)
	if err == nil {
		err = dst.Sync()
	}
	if closed := dst.Close(); err == nil {
		err = closed
	}
	if err == nil {
		var got string
		if got, err = fileSum(part); err == nil && got != sum {
			err = errors.New("копія не збігається")
		}
	}
	if err == nil {
		err = os.Rename(part, to)
	}
	if err != nil {
		_ = os.Remove(part)
	}
	return err
}

func fileSum(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

// safeFileName keeps the title readable in any alphabet and legal in Windows.
func safeFileName(title string) string {
	name := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(`<>:"/\|?*`, r) {
			return ' '
		}
		return r
	}, title)
	name = strings.Join(strings.Fields(name), " ")
	if r := []rune(name); len(r) > 80 {
		name = string(r[:80])
	}
	name = strings.Trim(name, ". ")
	stem, _, _ := strings.Cut(strings.ToUpper(name), ".")
	reserved := stem == "CON" || stem == "PRN" || stem == "AUX" || stem == "NUL" ||
		len(stem) == 4 && (strings.HasPrefix(stem, "COM") || strings.HasPrefix(stem, "LPT")) && stem[3] >= '0' && stem[3] <= '9'
	if name == "" || reserved {
		return strings.TrimSpace("Відео " + time.Now().Format("2006-01-02") + " " + name)
	}
	return name
}
