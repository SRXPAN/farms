package server

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"farms/internal/artpack"
	"farms/internal/db"
	"farms/internal/rights"
)

func (s *Server) artRoutes() {
	s.mux.HandleFunc("GET /api/studio/art", s.artList)
	s.mux.HandleFunc("POST /api/studio/art/import", s.artImport)
	s.mux.HandleFunc("POST /api/studio/art/decision", s.artDecision)
	s.mux.HandleFunc("POST /api/studio/art/pictures", s.artPictures)
	s.mux.HandleFunc("GET /media/art/{brand}/{key}/{file}", s.artFile)
}

func (s *Server) artList(w http.ResponseWriter, r *http.Request) {
	ctx, b := r.Context(), r.URL.Query().Get("brand")
	if _, err := s.opts.Store.GetBrandByID(ctx, b); err != nil {
		writeErr(w, 404, errors.New("бренд не знайдено"))
		return
	}
	items, err := s.opts.Store.ArtLibrary(ctx, b)
	platforms, pErr := s.opts.Store.BrandPlatforms(ctx, b)
	if err != nil || pErr != nil {
		writeErr(w, 500, errors.New("не вдалося прочитати бібліотеку"))
		return
	}
	writeJSON(w, 200, map[string]any{"items": items, "kinds": rights.Kinds(), "platforms": platforms})
}

func (s *Server) artImport(w http.ResponseWriter, r *http.Request) {
	ctx, b := r.Context(), r.URL.Query().Get("brand")
	if _, err := s.opts.Store.GetBrandByID(ctx, b); err != nil {
		writeErr(w, 404, errors.New("бренд не знайдено"))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, artpack.MaxBytes)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		writeErr(w, 413, errors.New("максимальний розмір ZIP — 64 МБ"))
		return
	}
	p, files, err := artpack.Read(raw)
	if err != nil {
		writeErr(w, 400, err)
		return
	}
	if ctx.Err() != nil {
		return
	}
	if err = p.Save(s.opts.Root, files); err != nil {
		writeErr(w, 422, errors.New("перевірте місце на диску й цілісність набору"))
		return
	}
	if err = s.opts.Store.ImportArt(ctx, b, p, p.Coverage(files)); err != nil {
		writeErr(w, 409, err)
		return
	}
	writeJSON(w, 200, map[string]string{"key": p.Key()})
}

func (s *Server) artFile(w http.ResponseWriter, r *http.Request) {
	a, err := s.opts.Store.ArtEdition(r.Context(), r.PathValue("brand"), r.PathValue("key"))
	f, ok := a.Pack.Lookup(r.PathValue("file"))
	if err != nil || !ok || a.Status == "revoked" {
		http.NotFound(w, r)
		return
	}
	raw, err := readArt(s.opts.Root, a.Key, f)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(raw)
}
func readArt(root, key string, f artpack.File) ([]byte, error) {
	path := filepath.Join(artpack.Dir(root, key), f.Name)
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() != int64(f.Size) {
		return nil, artpack.ErrPack
	}
	data, err := os.ReadFile(path)
	if err != nil || artpack.Hash(data) != f.SHA {
		return nil, artpack.ErrPack
	}
	return data, nil
}

func (s *Server) artDecision(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Brand   string       `json:"brand_id"`
		Key     string       `json:"key"`
		Version int          `json:"version"`
		Grant   rights.Grant `json:"grant"`
	}
	if decodeJSON(r, &in) != nil || in.Version < 1 {
		writeErr(w, 400, artpack.ErrPack)
		return
	}
	a, err := s.opts.Store.ArtEdition(r.Context(), in.Brand, in.Key)
	if err != nil {
		writeErr(w, 404, errors.New("набір не знайдено"))
		return
	}
	if in.Grant.Kind != rights.Denied {
		if err = a.Pack.Verify(s.opts.Root); err != nil {
			writeErr(w, 422, err)
			return
		}
	}
	if err = s.opts.Store.DecideArt(r.Context(), in.Brand, in.Key, in.Version, in.Grant, time.Now()); err != nil {
		code := 400
		if errors.Is(err, db.ErrArtChanged) {
			code = 409
		}
		writeErr(w, code, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) artPictures(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Brand  string   `json:"brand_id"`
		Topic  string   `json:"topic_id"`
		Key    string   `json:"key"`
		Files  []string `json:"files"`
		Scenes []int    `json:"scenes"`
	}
	if decodeJSON(r, &in) != nil || len(in.Files) < 1 || len(in.Files) > 12 || len(in.Scenes) > 100 || slices.ContainsFunc(in.Scenes, func(i int) bool { return i < 1 || i > 100 }) {
		writeErr(w, 400, errors.New("виберіть 1–12 ілюстрацій та номери сцен від 1 до 100"))
		return
	}
	ctx := r.Context()
	t, err := s.opts.Store.GetTopic(ctx, in.Topic)
	if err != nil || t.BrandID != in.Brand {
		writeErr(w, 404, errors.New("тему не знайдено"))
		return
	}
	lock, err := db.AcquireDaemonLock(db.StageLockPath(s.opts.LockPath, db.StageProduce))
	if err != nil {
		writeErr(w, 409, errors.New("виробництво зайняте"))
		return
	}
	defer lock.Release()
	a, err := s.opts.Store.ArtEdition(ctx, in.Brand, in.Key)
	if err != nil || a.Allowed() != nil {
		writeErr(w, 409, db.ErrArtChanged)
		return
	}
	old, err := s.opts.Store.Pictures(ctx, t.BrandID, t.ID)
	if err != nil {
		writeErr(w, 500, artpack.ErrPack)
		return
	}
	seen := map[string]bool{}
	for _, p := range old {
		if p.Key == a.Key {
			seen[p.Name] = true
		}
	}
	for _, name := range in.Files {
		f, ok := a.Pack.Lookup(name)
		if !ok || f.Role != "illustration" {
			writeErr(w, 400, artpack.ErrPack)
			return
		}
	}
	added := 0
	for _, name := range in.Files {
		if seen[name] {
			continue
		}
		f, _ := a.Pack.Lookup(name)
		raw, err := readArt(s.opts.Root, a.Key, f)
		if err != nil {
			writeErr(w, 422, artpack.ErrPack)
			return
		}
		link := db.Picture{Name: f.Name, Key: a.Key, Tags: f.Tags, Scenes: in.Scenes}
		if _, err = s.keepIllustration(ctx, t, raw, ".png", strings.Join(f.Tags, " "), a.Grant, link); err != nil {
			writeErr(w, 422, fmt.Errorf("%s: %w. Готові ілюстрації збережено, спробуйте ще раз", name, err))
			return
		}
		seen[name] = true
		added++
	}
	writeJSON(w, 200, map[string]int{"added": added})
}
