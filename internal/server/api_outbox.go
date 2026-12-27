package server

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"farms/internal/db"
	"farms/internal/diskguard"
	"farms/internal/models"
	"farms/internal/outbox"
	"farms/internal/pipeline"
)

func (s *Server) handlePublications(w http.ResponseWriter, r *http.Request) {
	pubs, err := s.opts.Store.ListOutboxPublications(r.Context(), r.URL.Query().Get("status"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	browser, err := s.opts.Store.ListBrowserPublications(r.Context(), r.URL.Query().Get("status"))
	if err != nil {
		writeErr(w, 500, err)
		return
	}
	pubs = append(pubs, browser...)
	androidPubs, err := s.opts.Store.ListAndroidPublications(r.Context(), r.URL.Query().Get("status"))
	if err != nil {
		writeErr(w, 500, err)
		return
	}
	pubs = append(pubs, androidPubs...)
	metaPubs, err := s.opts.Store.ListMetaPublications(r.Context(), r.URL.Query().Get("status"))
	if err != nil {
		writeErr(w, 500, err)
		return
	}
	pubs = append(pubs, metaPubs...)
	slices.SortFunc(pubs, func(a, b db.PublicationDetail) int {
		if c := strings.Compare(a.ScheduledAt, b.ScheduledAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	accounts, err := s.opts.Store.PublisherAccounts(r.Context(), "")
	if err != nil {
		writeErr(w, 500, err)
		return
	}
	byID := map[string]db.PublisherAccount{}
	for _, a := range accounts {
		byID[a.ID] = a
	}
	type row struct {
		db.PublisherSettings
		Health      string `json:"health_status"`
		Session     string `json:"session_status"`
		Screenshot  bool   `json:"screenshot"`
		ID          string `json:"id"`
		VariantID   string `json:"variant_id"`
		AccountID   string `json:"account_id"`
		Platform    string `json:"platform"`
		Handle      string `json:"handle"`
		BrandName   string `json:"brand_name"`
		Status      string `json:"status"`
		ScheduledAt string `json:"scheduled_at"`
		PostURL     string `json:"post_url"`
		Dir         string `json:"dir"`
		Caption     string `json:"caption_text"`
		ErrorCode   string `json:"error_code"`
		Visibility  string `json:"studio_visibility"`
		ErrorReason string `json:"error_reason"`
		TrackingURL string `json:"tracking_url"`
	}
	out := make([]row, 0, len(pubs))
	for _, p := range pubs {
		dir, _, _, _ := outbox.PackageDir(s.opts.Root, p)
		a := byID[p.AccountID]
		out = append(out, row{a.PublisherSettings, a.HealthStatus, a.Session, a.Screenshot != "", p.ID, p.VariantID, p.AccountID, p.Platform, p.Handle, p.BrandName, p.Status,
			p.ScheduledAt, deref(p.PostURL), dir, p.CaptionText, deref(p.ErrorCode), p.Visibility, deref(p.ErrorReason), p.TrackingURL})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleApprove(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Force bool  `json:"force"`
		Seen  int64 `json:"seen"` // the check on the screen of the person, zero for a page without it
	}
	if r.ContentLength != 0 {
		if err := decodeJSON(r, &body); err != nil {
			writeErr(w, 400, err)
			return
		}
	}
	if err := s.opts.Store.ApproveReviewed(r.Context(), id, time.Now(), body.Force, body.Seen); err != nil {
		writeErr(w, approvalStatus(err), err)
		return
	}
	s.feed.add("info", "Варіант "+id+" схвалено -> READY")
	writeJSON(w, http.StatusOK, map[string]string{"status": "READY"})
}

// handleExport schedules READY variants and exports due packages (isolated per package).
func (s *Server) handleExport(w http.ResponseWriter, r *http.Request) {
	if s.run.isRunning() {
		writeErr(w, http.StatusConflict, errors.New("дочекайтеся завершення прогону конвеєра"))
		return
	}
	cfg, err := s.loadConfig()
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	lock, err := db.AcquireDaemonLock(s.opts.LockPath)
	if err != nil {
		writeErr(w, 409, err)
		return
	}
	defer lock.Release()
	if err = diskguard.EnsureLocked(r.Context(), s.opts.Store, s.opts.Root, cfg); err != nil {
		s.bot.Notify(r.Context(), "disk", "Disk Guard: старт заблоковано", "")
		writeErr(w, 409, err)
		return
	}
	defer s.bot.Changes(r.Context(), s.opts.Store, time.Now())
	sum, err := pipeline.ScheduleAndExport(r.Context(), s.opts.Root, cfg, s.opts.Store, s.opts.Logger)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	s.feed.add("info", fmt.Sprintf("Export to Outbox: експортовано %d, з помилкою %d", sum.PublicationsExported, sum.PublicationsFailed))
	for _, warn := range sum.Warnings {
		s.feed.add("warn", warn)
	}
	writeJSON(w, http.StatusOK, sum)
}

// handleConfirm mirrors `factory publish confirm <id> --url <post_url>`.
func (s *Server) handleConfirm(w http.ResponseWriter, r *http.Request) {
	var body struct {
		URL        string `json:"url"`
		Visibility string `json:"visibility"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	u := strings.TrimSpace(body.URL)
	if !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") {
		writeErr(w, http.StatusBadRequest, errors.New("вкажіть повний URL опублікованого відео (https://...)"))
		return
	}
	id := r.PathValue("id")
	if err := s.opts.Store.ConfirmExport(r.Context(), id, u, body.Visibility, time.Now()); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.feed.add("info", "Публікацію "+id+" підтверджено -> PUBLISHED")
	writeJSON(w, http.StatusOK, map[string]string{"status": "PUBLISHED"})
}

func (s *Server) handleResolve(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Action     string `json:"action"`
		Verified   bool   `json:"verified"`
		URL        string `json:"url"`
		Visibility string `json:"visibility"`
	}
	if err := decodeJSON(r, &b); err != nil || !b.Verified {
		writeErr(w, 400, errors.New("підтвердьте перевірку слота на платформі"))
		return
	}
	if err := s.opts.Store.ResolvePublication(r.Context(), r.PathValue("id"), b.Action, b.URL, b.Visibility, time.Now()); err != nil {
		writeErr(w, 400, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// handleOpenFolder opens an exported package folder in Windows Explorer for manual upload.
func (s *Server) handleOpenFolder(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	pubs, err := s.opts.Store.ListOutboxPublications(r.Context(), "")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	for _, p := range pubs {
		if p.ID != id {
			continue
		}
		dir, _, _, dErr := outbox.PackageDir(s.opts.Root, p)
		if dErr != nil {
			writeErr(w, http.StatusBadRequest, dErr)
			return
		}
		if _, sErr := os.Stat(dir); sErr != nil {
			writeErr(w, http.StatusNotFound, errors.New("пакет ще не експортовано"))
			return
		}
		if runtime.GOOS != "windows" {
			writeJSON(w, http.StatusOK, map[string]string{"dir": dir})
			return
		}
		_ = exec.Command("explorer.exe", dir).Start()
		writeJSON(w, http.StatusOK, map[string]string{"dir": dir})
		return
	}
	writeErr(w, http.StatusNotFound, fmt.Errorf("публікацію %s не знайдено", id))
}

// handleMedia streams a variant's video.mp4, cover.jpg or subs.ass. Files are looked up by entity
// ID in SQLite (never by a client-supplied path) and must resolve inside temp/, outbox/ or data/.
func (s *Server) handleMedia(w http.ResponseWriter, r *http.Request) {
	id, kind := r.PathValue("id"), r.PathValue("kind")
	if !models.IsValidSafeID(id) {
		http.Error(w, "bad id", http.StatusBadRequest)
		return
	}
	v, err := s.opts.Store.GetVariantView(r.Context(), id)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	var p, ctype string
	switch kind {
	case "video":
		p, ctype = s.mediaPath(r.Context(), v, deref(v.VideoPath), "video.mp4"), "video/mp4"
	case "cover":
		p, ctype = s.mediaPath(r.Context(), v, deref(v.CoverPath), "cover.jpg"), "image/jpeg"
	case "subs":
		if vp := deref(v.VideoPath); vp != "" {
			p, ctype = filepath.Join(filepath.Dir(vp), "subs.ass"), "text/plain; charset=utf-8"
		}
	case "srt", "vtt":
		s.serveEditorSubs(w, r, v, kind)
		return
	default:
		http.Error(w, "unknown media kind", http.StatusBadRequest)
		return
	}
	s.serveProjectFile(w, r, p, ctype)
}

func (s *Server) serveEditorSubs(w http.ResponseWriter, r *http.Request, v db.VariantView, kind string) {
	filename, ctype := "subs.srt", "text/plain; charset=utf-8"
	if kind == "vtt" {
		filename, ctype = "subs.vtt", "text/vtt; charset=utf-8"
	}
	vp := deref(v.VideoPath)
	dirs := []string{}
	if vp != "" {
		dirs = append(dirs, filepath.Dir(vp))
	}
	if mp := s.mediaPath(r.Context(), v, vp, "video.mp4"); mp != "" {
		d := filepath.Dir(mp)
		if len(dirs) == 0 || dirs[0] != d {
			dirs = append(dirs, d)
		}
	}
	for _, d := range dirs {
		if safe, err := s.safeProjectPath(filepath.Join(d, filename)); err == nil {
			if info, sErr := os.Stat(safe); sErr == nil && !info.IsDir() {
				w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
				s.serveProjectFile(w, r, safe, ctype)
				return
			}
		}
	}
	for _, d := range dirs {
		safe, err := s.safeProjectPath(filepath.Join(d, "subs.ass"))
		if err != nil {
			continue
		}
		raw, rErr := os.ReadFile(safe)
		if rErr != nil {
			continue
		}
		var seconds float64
		if v.DurationSec != nil {
			seconds = *v.DurationSec
		}
		body := outbox.SRT(string(raw), seconds)
		if kind == "vtt" {
			body = outbox.VTT(string(raw), seconds)
		}
		if body == "" {
			continue
		}
		w.Header().Set("Content-Type", ctype)
		w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(body))
		return
	}
	http.Error(w, "not found", http.StatusNotFound)
}

// safeProjectPath resolves p (absolute, or relative to the project root) after symlinks and
// allows it only inside <root>/temp, <root>/outbox or <root>/data.
func (s *Server) safeProjectPath(p string) (string, error) {
	if strings.TrimSpace(p) == "" {
		return "", errors.New("порожній шлях")
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(s.opts.Root, p)
	}
	resolved, err := filepath.EvalSymlinks(p)
	if err != nil {
		return "", err
	}
	root, err := filepath.EvalSymlinks(s.opts.Root)
	if err != nil {
		return "", err
	}
	for _, allowed := range []string{"temp", "outbox", "data", filepath.Join("config", "mascots")} {
		base := filepath.Join(root, allowed)
		rel, rErr := filepath.Rel(base, resolved)
		if rErr == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel) {
			return resolved, nil
		}
	}
	return "", errors.New("шлях поза робочими директоріями проєкту")
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
