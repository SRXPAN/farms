package server

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"farms/internal/artpack"
	"farms/internal/cloudart"
)

func (s *Server) cloudArtRoutes() {
	s.mux.HandleFunc("GET /api/studio/art/orders", s.cloudList)
	s.mux.HandleFunc("POST /api/studio/art/orders", s.cloudDraft)
	s.mux.HandleFunc("GET /api/studio/art/orders/{id}", s.cloudOne)
	s.mux.HandleFunc("PUT /api/studio/art/orders/{id}", s.cloudDraft)
	s.mux.HandleFunc("DELETE /api/studio/art/orders/{id}", s.cloudDelete)
	s.mux.HandleFunc("POST /api/studio/art/orders/{id}/reference", s.cloudReference)
	s.mux.HandleFunc("POST /api/studio/art/orders/{id}/quote", s.cloudQuote)
	s.mux.HandleFunc("POST /api/studio/art/orders/{id}/agree", s.cloudAgree)
	s.mux.HandleFunc("POST /api/studio/art/orders/{id}/{action}", s.cloudAction)
	s.mux.HandleFunc("GET /media/art-order/{id}/{file}", s.cloudFile)
}

type cloudView struct {
	cloudart.Order
	Calls     []cloudart.Call `json:"calls"`
	Parts     []cloudart.Part `json:"parts"`
	Used      int             `json:"used_calls"`
	UsedMicro int64           `json:"used_micro"`
	Lack      string          `json:"lack"`
	Connected bool            `json:"connected"`
}

func (s *Server) cloudShow(ctx context.Context, o cloudart.Order) (cloudView, error) {
	calls, err := s.opts.Store.CloudCalls(ctx, o.ID)
	v := cloudView{Order: o, Calls: calls, Parts: cloudart.Parts(), Lack: cloudart.Ready(calls)}
	for i := range o.Outfits {
		if p, ok := o.PartOf("outfit_" + string(rune('1'+i))); ok {
			v.Parts = append(v.Parts, p)
		}
	}
	v.Used, v.UsedMicro = cloudart.Used(calls)
	key, _ := s.falNow()
	v.Connected = key != ""
	return v, err
}

// cloudReply answers with the present state of an order, so a window never guesses.
func (s *Server) cloudReply(w http.ResponseWriter, r *http.Request, id string) {
	o, err := s.opts.Store.CloudOrder(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, errors.New("замовлення не знайдено"))
		return
	}
	v, err := s.cloudShow(r.Context(), o)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, errors.New("не вдалося прочитати замовлення"))
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func cloudFail(w http.ResponseWriter, err error) {
	code := http.StatusBadRequest
	var t *cloudart.Trouble
	switch {
	case errors.Is(err, cloudart.ErrChanged):
		code = http.StatusConflict
	case errors.As(err, &t):
		code = http.StatusBadGateway
	case errors.Is(err, cloudart.ErrNotSent) || errors.Is(err, cloudart.ErrLost):
		code, err = http.StatusBadGateway, errors.New("fal.ai не відповідає. Перевірте інтернет і повторіть")
	}
	writeErr(w, code, err)
}

func (s *Server) cloudList(w http.ResponseWriter, r *http.Request) {
	list, err := s.opts.Store.CloudOrders(r.Context(), r.URL.Query().Get("brand"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, errors.New("не вдалося прочитати замовлення"))
		return
	}
	key, _ := s.falNow()
	writeJSON(w, http.StatusOK, map[string]any{"items": list, "connected": key != ""})
}

func (s *Server) cloudOne(w http.ResponseWriter, r *http.Request) {
	s.cloudReply(w, r, r.PathValue("id"))
}

func (s *Server) cloudDraft(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Brand string   `json:"brand_id"`
		Name  string   `json:"name"`
		Look  string   `json:"look"`
		Refs  []string `json:"refs"`
	}
	if decodeJSON(r, &in) != nil {
		invalid(w)
		return
	}
	ctx, id := r.Context(), r.PathValue("id")
	o := cloudart.Order{ID: id, Brand: in.Brand}
	if id == "" {
		if _, err := s.opts.Store.GetBrandByID(ctx, in.Brand); err != nil {
			writeErr(w, http.StatusNotFound, errors.New("бренд не знайдено"))
			return
		}
		o.ID = cloudart.NewID("art_")
		o.Character = "drawn_" + strings.TrimPrefix(o.ID, "art_")
	} else {
		old, err := s.opts.Store.CloudOrder(ctx, id)
		if err != nil {
			writeErr(w, http.StatusNotFound, errors.New("замовлення не знайдено"))
			return
		}
		o = old
	}
	var err error
	if o.Name = strings.Join(strings.Fields(in.Name), " "); !artpack.Description(o.Name) || len([]rune(o.Name)) > 40 {
		writeErr(w, http.StatusBadRequest, errors.New("назвіть персонажа: до 40 букв і цифр"))
		return
	}
	if o.Look, err = cloudart.Describe(in.Look); err != nil {
		cloudFail(w, err)
		return
	}
	if slices.ContainsFunc(in.Refs, func(sha string) bool { return !slices.Contains(o.Refs, sha) }) {
		cloudFail(w, cloudart.ErrChanged)
		return
	}
	o.Refs = in.Refs
	if err = s.opts.Store.CloudDraft(ctx, o, time.Now()); err != nil {
		cloudFail(w, err)
		return
	}
	s.cloudReply(w, r, o.ID)
}

// cloudReference takes one picture of the owner. A clean copy stays here until the consent.
func (s *Server) cloudReference(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	o, err := s.opts.Store.CloudOrder(ctx, r.PathValue("id"))
	if err != nil || o.State != cloudart.Draft {
		cloudFail(w, cloudart.ErrChanged)
		return
	}
	if len(o.Refs) >= cloudart.MaxRefs {
		writeErr(w, http.StatusBadRequest, errors.New("досить трьох зображень"))
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 24<<20))
	if err != nil {
		writeErr(w, http.StatusRequestEntityTooLarge, errors.New("зображення більше за 24 МБ"))
		return
	}
	clean, err := cloudart.Clean(raw)
	if err != nil {
		cloudFail(w, err)
		return
	}
	sha, err := cloudart.Keep(cloudart.Dir(s.opts.Root, o.ID), clean)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, errors.New("не вдалося зберегти, перевірте місце на диску"))
		return
	}
	if !slices.Contains(o.Refs, sha) {
		o.Refs = append(o.Refs, sha)
	}
	if err = s.opts.Store.CloudDraft(ctx, o, time.Now()); err != nil {
		cloudFail(w, err)
		return
	}
	s.cloudReply(w, r, o.ID)
}

func (s *Server) cloudDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.opts.Store.CloudDelete(r.Context(), id); err != nil {
		cloudFail(w, err)
		return
	}
	if cloudID.MatchString(id) {
		_ = os.RemoveAll(cloudart.Dir(s.opts.Root, id))
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

var (
	cloudID    = regexp.MustCompile(`^art_[a-f0-9]{12}$`)
	cloudImage = regexp.MustCompile(`^[a-f0-9]{64}\.png$`)
	cloudLook  = regexp.MustCompile(`^look_[a-zA-Z0-9_]{1,30}\.jpg$`)
)

// cloudFile shows a picture of an order. Only the names the program itself gives are opened.
func (s *Server) cloudFile(w http.ResponseWriter, r *http.Request) {
	id, file := r.PathValue("id"), r.PathValue("file")
	if _, err := s.opts.Store.CloudOrder(r.Context(), id); !cloudID.MatchString(id) || errors.Is(err, sql.ErrNoRows) || err != nil {
		http.NotFound(w, r)
		return
	}
	dir := cloudart.Dir(s.opts.Root, id)
	w.Header().Set("Cache-Control", "no-store")
	switch {
	case cloudImage.MatchString(file):
		raw, err := cloudart.Open(dir, strings.TrimSuffix(file, ".png"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(raw)
	case cloudLook.MatchString(file):
		raw, err := os.ReadFile(filepath.Join(cloudart.LayerDir(s.opts.Root, id), file))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write(raw)
	default:
		http.NotFound(w, r)
	}
}
