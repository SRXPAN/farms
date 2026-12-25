package server

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"farms/internal/audioassets"
	"farms/internal/db"
	"farms/internal/pipeline"
)

func (s *Server) studioU3Routes() {
	s.mux.HandleFunc("GET /api/assets/{kind}", s.handleAssetsList)
	s.mux.HandleFunc("POST /api/assets/{kind}", s.handleAssetUpload)
	s.mux.HandleFunc("DELETE /api/assets/{kind}/{file}", s.handleAssetDelete)
	s.mux.HandleFunc("POST /api/assets/{kind}/{file}/toggle", s.handleAssetToggle)
	s.mux.HandleFunc("GET /media/asset/{kind}/{file}", s.handleAssetServe)
	s.mux.HandleFunc("GET /api/studio/u3", s.handleStudioU3Get)
	s.mux.HandleFunc("PUT /api/studio/u3", s.handleStudioU3Put)
	s.mux.HandleFunc("POST /api/studio/qc-check", s.handleStudioQCCheck)
	s.mux.HandleFunc("POST /api/variants/{id}/reject", s.handleVariantReject)
	s.mux.HandleFunc("POST /api/channels/{id}/test-proxy", s.handleChannelTestProxy)
}

var assetExts = map[string][]string{
	"music":    {".mp3", ".wav", ".m4a", ".ogg", ".flac"},
	"sfx":      {".mp3", ".wav", ".ogg"},
	"memes":    {".mp4", ".mov", ".webm"},
	"overlays": {".png", ".jpg", ".jpeg", ".webp"},
}

var assetMIME = map[string]string{
	".mp3": "audio/mpeg", ".wav": "audio/wav", ".m4a": "audio/mp4", ".ogg": "audio/ogg", ".flac": "audio/flac",
	".mp4": "video/mp4", ".mov": "video/quicktime", ".webm": "video/webm",
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".webp": "image/webp",
}

var safeFileRe = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,100}$`)

func sanitizeAssetName(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	stem := strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
	stem = strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, stem)
	stem = strings.Trim(stem, "_-.")
	if stem == "" {
		stem = "asset"
	}
	if len(stem) > 64 {
		stem = stem[:64]
	}
	return stem + ext
}

func (s *Server) disabledAssetsPath() string { return audioassets.DisabledPath(s.opts.Root) }

// readDisabledAssets is the same map the render and delivery checks use (audioassets.Disabled).
func (s *Server) readDisabledAssets() map[string]bool { return audioassets.Disabled(s.opts.Root) }

func (s *Server) writeDisabledAssets(m map[string]bool) error {
	p := s.disabledAssetsPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return os.WriteFile(p, raw, 0o644)
}

func (s *Server) handleAssetsList(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	exts, ok := assetExts[kind]
	if !ok {
		writeErr(w, http.StatusBadRequest, errors.New("невідомий тип активів"))
		return
	}
	dir := filepath.Join(s.opts.Root, "data", "assets", kind)
	entries, _ := os.ReadDir(dir)
	disabled := s.readDisabledAssets()
	type item struct {
		Name    string `json:"name"`
		Size    int64  `json:"size"`
		Enabled bool   `json:"enabled"`
		URL     string `json:"url"`
		Ext     string `json:"ext"`
	}
	list := []item{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if !slices.Contains(exts, ext) || !safeFileRe.MatchString(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		list = append(list, item{
			Name: e.Name(), Size: info.Size(), Enabled: !disabled[kind+"/"+e.Name()],
			URL: "/media/asset/" + kind + "/" + url.PathEscape(e.Name()), Ext: ext,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"kind": kind, "files": list})
}

func (s *Server) handleAssetUpload(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	exts, ok := assetExts[kind]
	if !ok {
		writeErr(w, http.StatusBadRequest, errors.New("невідомий тип активів"))
		return
	}
	const maxBytes = 50 << 20
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes+4096)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("файл завеликий (макс. 50 МБ)"))
		return
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	f, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("оберіть файл"))
		return
	}
	defer f.Close()
	name := sanitizeAssetName(hdr.Filename)
	if !slices.Contains(exts, strings.ToLower(filepath.Ext(name))) {
		writeErr(w, http.StatusBadRequest, errors.New("непідтримуване розширення файлу"))
		return
	}
	dir := filepath.Join(s.opts.Root, "data", "assets", kind)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	dstPath := filepath.Join(dir, name)
	dst, err := os.Create(dstPath + ".part")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if _, err := io.Copy(dst, io.LimitReader(f, maxBytes)); err != nil {
		dst.Close()
		_ = os.Remove(dstPath + ".part")
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	_ = dst.Close()
	if err := os.Rename(dstPath+".part", dstPath); err != nil {
		_ = os.Remove(dstPath + ".part")
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	s.invalidateStorage()
	writeJSON(w, http.StatusCreated, map[string]any{"name": name, "kind": kind, "url": "/media/asset/" + kind + "/" + url.PathEscape(name)})
}

func (s *Server) handleAssetDelete(w http.ResponseWriter, r *http.Request) {
	kind, file := r.PathValue("kind"), r.PathValue("file")
	if _, ok := assetExts[kind]; !ok || !safeFileRe.MatchString(file) {
		writeErr(w, http.StatusBadRequest, errors.New("некоректна назва файлу"))
		return
	}
	full := filepath.Join(s.opts.Root, "data", "assets", kind, file)
	if err := os.Remove(full); err != nil {
		writeErr(w, http.StatusNotFound, errors.New("файл не знайдено"))
		return
	}
	d := s.readDisabledAssets()
	delete(d, kind+"/"+file)
	_ = s.writeDisabledAssets(d)
	s.invalidateStorage()
	writeJSON(w, http.StatusOK, map[string]string{"deleted": file})
}

func (s *Server) handleAssetToggle(w http.ResponseWriter, r *http.Request) {
	kind, file := r.PathValue("kind"), r.PathValue("file")
	if _, ok := assetExts[kind]; !ok || !safeFileRe.MatchString(file) {
		writeErr(w, http.StatusBadRequest, errors.New("некоректна назва файлу"))
		return
	}
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	d := s.readDisabledAssets()
	key := kind + "/" + file
	if body.Enabled {
		delete(d, key)
	} else {
		d[key] = true
	}
	if err := s.writeDisabledAssets(d); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"name": file, "enabled": body.Enabled})
}

func (s *Server) handleAssetServe(w http.ResponseWriter, r *http.Request) {
	kind, file := r.PathValue("kind"), r.PathValue("file")
	if _, ok := assetExts[kind]; !ok || !safeFileRe.MatchString(file) {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p := filepath.Join(s.opts.Root, "data", "assets", kind, file)
	ctype := assetMIME[strings.ToLower(filepath.Ext(file))]
	if ctype == "" {
		ctype = "application/octet-stream"
	}
	s.serveProjectFile(w, r, p, ctype)
}

func (s *Server) handleStudioU3Get(w http.ResponseWriter, r *http.Request) {
	brandID := r.URL.Query().Get("brand")
	u, err := s.opts.Store.GetStudioU3(r.Context(), brandID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, u)
}

func (s *Server) handleStudioU3Put(w http.ResponseWriter, r *http.Request) {
	var req struct {
		BrandID  string      `json:"brand_id"`
		Settings db.StudioU3 `json:"settings"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := s.opts.Store.SetStudioU3(r.Context(), req.BrandID, req.Settings, time.Now()); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.feed.add("info", "Оновлено розширені параметри студії для "+req.BrandID)
	writeJSON(w, http.StatusOK, req.Settings)
}

func (s *Server) handleStudioQCCheck(w http.ResponseWriter, r *http.Request) {
	var body struct {
		VariantID string `json:"variant_id"`
		BrandID   string `json:"brand_id"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	list, err := s.studioVideos(r.Context(), body.BrandID, body.VariantID, 1, false)
	if err != nil || len(list) == 0 {
		writeErr(w, http.StatusNotFound, errors.New("немає готового відео для перевірки"))
		return
	}
	cfg, _ := s.loadConfig()
	rep, err := pipeline.InspectAgain(r.Context(), s.opts.Root, cfg, s.opts.Store, list[0].Variant)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"variant_id": list[0].ID, "report": rep})
}

func (s *Server) handleVariantReject(w http.ResponseWriter, r *http.Request) {
	if err := s.opts.Store.RejectVariantToQuarantine(r.Context(), r.PathValue("id"), time.Now()); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.feed.add("info", "Відео відправлено на переробку: "+r.PathValue("id"))
	writeJSON(w, http.StatusOK, map[string]string{"status": "QUARANTINE"})
}

func (s *Server) handleChannelTestProxy(w http.ResponseWriter, r *http.Request) {
	accounts, err := s.opts.Store.PublisherAccounts(r.Context(), "")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	idx := slices.IndexFunc(accounts, func(a db.PublisherAccount) bool { return a.ID == r.PathValue("id") })
	if idx < 0 {
		writeErr(w, http.StatusNotFound, errors.New("канал не знайдено"))
		return
	}
	a := accounts[idx]
	key := strings.TrimSpace(a.ProxyKey)
	if key == "" {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "detail": "Проксі не задано для каналу"})
		return
	}
	cfg, _ := s.loadConfig()
	raw, ok := cfg.LookupSecret(key)
	if !ok || strings.TrimSpace(raw) == "" {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "detail": "Ключ " + key + " порожній у .env"})
		return
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "detail": "Некоректний формат проксі URL"})
		return
	}
	start := time.Now()
	conn, err := net.DialTimeout("tcp", u.Host, 4*time.Second)
	ms := time.Since(start).Milliseconds()
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "host": u.Hostname(), "detail": "Збій з’єднання з " + u.Hostname()})
		return
	}
	_ = conn.Close()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "host": u.Hostname(), "latency_ms": ms, "detail": "OK · " + u.Hostname()})
}
