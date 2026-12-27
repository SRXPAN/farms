package server

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"farms/internal/db"
	"farms/internal/mascots"
)

func (s *Server) mascotRoutes() {
	s.artRoutes()
	s.mux.HandleFunc("GET /api/studio/host", s.handleHostGet)
	s.mux.HandleFunc("PUT /api/studio/host", s.handleHostPut)
	s.mux.HandleFunc("GET /media/mascot/{id}", func(w http.ResponseWriter, r *http.Request) {
		path := mascots.Preview(s.opts.Root, r.PathValue("id"))
		if path == "" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		s.serveProjectFile(w, r, path, "image/png")
	})
}

type hostView struct {
	Settings db.HostStyle `json:"settings"`
	Mascots  []hostChoice `json:"mascots"`
	// Now is the character the next video gets, nil when there is none.
	Now *hostChoice `json:"now"`
}

type hostChoice struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url"`
	Hue  int    `json:"hue"`
	// Motion is what the picture can do: full, basic or flat.
	Motion string `json:"motion"`
}

func (s *Server) hostView(r *http.Request, brandID string) (hostView, error) {
	style, order, err := s.opts.Store.GetHostStyle(r.Context(), brandID)
	if err != nil {
		return hostView{}, err
	}
	out := hostView{Settings: style, Mascots: []hostChoice{}}
	for _, m := range mascots.List(s.opts.Root) {
		out.Mascots = append(out.Mascots, hostChoice{ID: m.ID, Name: m.Name, URL: "/media/mascot/" + m.ID, Motion: m.Motion})
	}
	editions, err := s.opts.Store.ArtLibrary(r.Context(), brandID)
	if err != nil {
		return out, err
	}
	for _, a := range editions {
		if a.Allowed() != nil {
			continue
		}
		link := "/media/art/" + url.PathEscape(brandID) + "/" + a.Key + "/head.png"
		item := hostChoice{ID: a.Choice(), Name: fmt.Sprintf("%s · %d", a.Pack.Name, a.Pack.Revision), URL: link, Motion: mascots.Basic}
		out.Mascots = append(out.Mascots, item)
		if style.Mascot == item.ID {
			item.Hue = style.MascotHue
			out.Now = &item
		}
	}
	if c, ok := mascots.Resolve(s.opts.Root, style.Mascot, style.MascotHue, order); ok {
		link := "/media/mascot/" + c.ID
		if file := c.File(); file != "" {
			link = "/media/asset/mascots/" + url.PathEscape(file)
		}
		out.Now = &hostChoice{ID: c.ID, Name: c.Name, URL: link, Hue: c.Hue, Motion: c.Motion}
	}
	return out, nil
}

func (s *Server) handleHostGet(w http.ResponseWriter, r *http.Request) {
	view, err := s.hostView(r, r.URL.Query().Get("brand"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleHostPut(w http.ResponseWriter, r *http.Request) {
	var req struct {
		BrandID  string       `json:"brand_id"`
		Settings db.HostStyle `json:"settings"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if strings.HasPrefix(req.Settings.Mascot, "art_") && len(req.Settings.Mascot) == 28 {
		a, err := s.opts.Store.ArtHost(r.Context(), req.BrandID, req.Settings.Mascot)
		if err != nil || a.Allowed() != nil || a.Pack.Verify(s.opts.Root) != nil {
			writeErr(w, 409, db.ErrArtChanged)
			return
		}
	} else if _, ok := mascots.Resolve(s.opts.Root, req.Settings.Mascot, 0, 0); !ok && req.Settings.Mascot != "" {
		writeErr(w, http.StatusBadRequest, errors.New("такого маскота немає або його вимкнено"))
		return
	}
	if err := s.opts.Store.SetHostStyle(r.Context(), req.BrandID, req.Settings, time.Now()); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.feed.add("info", "Оновлено маскота й темп монтажу для "+req.BrandID)
	view, err := s.hostView(r, req.BrandID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}
