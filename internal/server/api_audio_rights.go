package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"farms/internal/audioassets"
	"farms/internal/commons"
)

const freePreviewAge = time.Hour

func (s *Server) audioRightsRoutes() {
	s.mux.HandleFunc("POST /api/assets/{kind}/{file}/rights", s.handleRightsGrant)
	s.mux.HandleFunc("DELETE /api/assets/{kind}/{file}/rights", s.handleRightsRevoke)
	s.mux.HandleFunc("GET /api/free-audio", s.handleFreeAudioSearch)
	s.mux.HandleFunc("POST /api/free-audio", s.handleFreeAudioImport)
	s.mux.HandleFunc("GET /media/free-audio", s.handleFreeAudioPreview)
}

func isAudioKind(kind string) bool { return kind == "music" || kind == "sfx" }

func (s *Server) handleRightsGrant(w http.ResponseWriter, r *http.Request) {
	kind, file := r.PathValue("kind"), r.PathValue("file")
	var body struct {
		audioassets.Grant
		Confirmed bool `json:"confirmed"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if !isAudioKind(kind) || !safeFileRe.MatchString(file) {
		writeErr(w, http.StatusBadRequest, errors.New("некоректна назва файлу"))
		return
	}
	if !body.Confirmed {
		writeErr(w, http.StatusBadRequest, errors.New("підтвердьте своє право на комерційне використання"))
		return
	}
	g := body.Grant
	for _, field := range []*string{&g.Title, &g.Author, &g.Source} {
		text := []rune(strings.Join(strings.Fields(*field), " "))
		*field = string(text[:min(len(text), 300)])
	}
	if err := audioassets.SaveGrant(s.opts.Root, kind, file, g, time.Now()); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.feed.add("info", "Підтверджено права на "+file)
	writeJSON(w, http.StatusOK, map[string]string{"name": file})
}

func (s *Server) handleRightsRevoke(w http.ResponseWriter, r *http.Request) {
	kind, file := r.PathValue("kind"), r.PathValue("file")
	if !isAudioKind(kind) || !safeFileRe.MatchString(file) {
		writeErr(w, http.StatusBadRequest, errors.New("некоректна назва файлу"))
		return
	}
	if err := audioassets.DropGrant(s.opts.Root, kind, file); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"name": file})
}

// writeFreeErr tells a busy archive from a real failure.
func writeFreeErr(w http.ResponseWriter, err error) {
	if errors.Is(err, commons.ErrBusy) {
		writeErr(w, http.StatusServiceUnavailable, err)
		return
	}
	writeErr(w, http.StatusBadGateway, err)
}

func (s *Server) handleFreeAudioSearch(w http.ResponseWriter, r *http.Request) {
	kind := r.URL.Query().Get("kind")
	if !isAudioKind(kind) {
		writeErr(w, http.StatusBadRequest, errors.New("невідомий тип активів"))
		return
	}
	s.freeMu.Lock() // one polite request at a time
	defer s.freeMu.Unlock()
	tracks, err := s.free.Search(r.Context(), kind, r.URL.Query().Get("q"))
	if err != nil {
		writeFreeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tracks": tracks})
}

// fetchFree keeps a listened track for an hour, so adding it does not download it again.
func (s *Server) fetchFree(ctx context.Context, title string) (commons.Track, string, error) {
	s.freeMu.Lock()
	defer s.freeMu.Unlock()
	track, err := s.free.Get(ctx, title)
	if err != nil {
		return track, "", err
	}
	dir := filepath.Join(s.opts.Root, "temp", "free_audio")
	old, _ := os.ReadDir(dir)
	for _, e := range old {
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > freePreviewAge {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
	path := filepath.Join(dir, titleHash(title)+track.Ext)
	if st, err := os.Stat(path); err == nil && st.Size() == track.Bytes {
		return track, path, nil
	}
	return track, path, s.free.Download(ctx, track, path)
}

func titleHash(title string) string {
	sum := sha256.Sum256([]byte(title))
	return hex.EncodeToString(sum[:8])
}

func (s *Server) handleFreeAudioPreview(w http.ResponseWriter, r *http.Request) {
	track, path, err := s.fetchFree(r.Context(), r.URL.Query().Get("title"))
	if err != nil {
		writeFreeErr(w, err)
		return
	}
	s.serveProjectFile(w, r, path, assetMIME[track.Ext])
}

func (s *Server) handleFreeAudioImport(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Kind  string `json:"kind"`
		Title string `json:"title"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if !isAudioKind(body.Kind) || !slices.Contains(assetExts[body.Kind], strings.ToLower(filepath.Ext(body.Title))) &&
		!strings.HasSuffix(strings.ToLower(body.Title), ".oga") {
		writeErr(w, http.StatusBadRequest, errors.New("цей формат тут не підтримується"))
		return
	}
	track, path, err := s.fetchFree(r.Context(), body.Title)
	if err != nil {
		writeFreeErr(w, err)
		return
	}
	// The hash keeps two titles that look the same after transliteration apart.
	name := strings.TrimSuffix(sanitizeAssetName(track.Name+track.Ext), track.Ext) + "-" + titleHash(track.Title)[:6] + track.Ext
	target := filepath.Join(s.opts.Root, "data", "assets", body.Kind, name)
	if _, err := os.Stat(target); err == nil {
		writeErr(w, http.StatusConflict, errors.New("цей файл уже додано"))
		return
	}
	if err := errors.Join(os.MkdirAll(filepath.Dir(target), 0o755), os.Rename(path, target)); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if err := audioassets.SaveGrant(s.opts.Root, body.Kind, name, audioassets.Grant{License: "cc0", Title: track.Name,
		Author: track.Author, Source: track.Page}, time.Now()); err != nil {
		_ = os.Remove(target)
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	s.invalidateStorage()
	s.feed.add("info", "Додано вільний звук: "+track.Name)
	writeJSON(w, http.StatusCreated, map[string]string{"name": name, "kind": body.Kind})
}
