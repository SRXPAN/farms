package server

import (
	"context"
	"net/http"
	"time"

	"farms/internal/feeds"
	"farms/internal/models"
	"farms/internal/pipeline"
)

func (s *Server) feedRoutes() {
	s.mux.HandleFunc("GET /api/feeds", s.listFeeds)
	s.mux.HandleFunc("POST /api/feeds", s.addFeed)
	s.mux.HandleFunc("PUT /api/feeds/{id}", s.updateFeed)
	s.mux.HandleFunc("DELETE /api/feeds/{id}", s.updateFeed)
	s.mux.HandleFunc("POST /api/feeds/poll", s.pollFeeds)
	s.mux.HandleFunc("POST /api/feeds/items/{id}/promote", s.promoteFeedItem)
	s.mux.HandleFunc("POST /api/feeds/items/{id}/dismiss", s.dismissFeedItem)
}

// articleExtractor returns nil when the config is unreadable: promotion then keeps the headline only.
func (s *Server) articleExtractor() feeds.ExtractFunc {
	cfg, err := s.loadConfig()
	if err != nil {
		return nil
	}
	return pipeline.ArticleExtractor(s.opts.Root, cfg, s.opts.Store, s.opts.Logger)
}

func (s *Server) listFeeds(w http.ResponseWriter, r *http.Request) {
	list, err := s.opts.Store.ListBrandFeeds(r.Context())
	if err != nil {
		writeErr(w, 500, err)
		return
	}
	items, err := s.opts.Store.ListFeedItems(r.Context(), r.URL.Query().Get("brand_id"), 50)
	if err != nil {
		writeErr(w, 500, err)
		return
	}
	writeJSON(w, 200, map[string]any{"feeds": list, "items": items})
}

func (s *Server) addFeed(w http.ResponseWriter, r *http.Request) {
	var body struct {
		BrandID         string `json:"brand_id"`
		Provider        string `json:"provider"`
		Target          string `json:"target"`
		Geo             string `json:"geo"`
		PollIntervalMin int    `json:"poll_interval_min"`
		AutoDraft       *bool  `json:"auto_draft"`
	}
	if decodeJSON(r, &body) != nil {
		invalid(w)
		return
	}
	now := time.Now()
	feed, err := s.opts.Store.AddBrandFeed(r.Context(), body.BrandID, body.Provider, body.Target, body.Geo, body.PollIntervalMin, now)
	if err != nil {
		writeErr(w, 400, err)
		return
	}
	if body.AutoDraft != nil && !*body.AutoDraft {
		if err := s.opts.Store.SetBrandFeedAutoDraft(r.Context(), feed.ID, false, now); err != nil {
			writeErr(w, 500, err)
			return
		}
		feed.AutoDraft = false
	}
	writeJSON(w, 201, feed)
}

func (s *Server) updateFeed(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !models.IsValidSafeID(id) {
		invalid(w)
		return
	}
	now := time.Now()
	if r.Method != http.MethodPut {
		if err := s.opts.Store.SetBrandFeedStatus(r.Context(), id, "DELETE", now); err != nil {
			writeErr(w, 400, err)
			return
		}
		writeJSON(w, 200, map[string]string{"id": id, "status": "DELETE"})
		return
	}
	var body struct {
		Status    string `json:"status"`
		AutoDraft *bool  `json:"auto_draft"`
	}
	if decodeJSON(r, &body) != nil || (body.Status != "" && body.Status != "ACTIVE" && body.Status != "PAUSED") || (body.Status == "" && body.AutoDraft == nil) {
		invalid(w)
		return
	}
	resp := map[string]any{"id": id}
	if body.Status != "" {
		if err := s.opts.Store.SetBrandFeedStatus(r.Context(), id, body.Status, now); err != nil {
			writeErr(w, 400, err)
			return
		}
		resp["status"] = body.Status
	}
	if body.AutoDraft != nil {
		if err := s.opts.Store.SetBrandFeedAutoDraft(r.Context(), id, *body.AutoDraft, now); err != nil {
			writeErr(w, 400, err)
			return
		}
		resp["auto_draft"] = *body.AutoDraft
	}
	writeJSON(w, 200, resp)
}

func (s *Server) pollFeeds(w http.ResponseWriter, r *http.Request) {
	var body struct {
		AutoDraft bool `json:"auto_draft"`
	}
	if r.ContentLength != 0 {
		if err := decodeJSON(r, &body); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
	}
	p := &feeds.Poller{Extract: s.articleExtractor()}
	rep, err := p.PollAll(r.Context(), s.opts.Store, true, body.AutoDraft)
	if err != nil {
		writeErr(w, 500, err)
		return
	}
	writeJSON(w, 200, rep)
}

func (s *Server) promoteFeedItem(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	top, err := s.opts.Store.PromoteFeedItemToTopic(r.Context(), id, time.Now())
	if err != nil {
		writeErr(w, 400, err)
		return
	}
	// The reader may close the page meanwhile; the article is still worth keeping.
	ctx := context.WithoutCancel(r.Context())
	if it, iErr := s.opts.Store.GetFeedItem(ctx, id); iErr == nil {
		(&feeds.Poller{Extract: s.articleExtractor()}).RecordArticleFact(ctx, s.opts.Store, it, time.Now())
	}
	writeJSON(w, 201, top)
}

func (s *Server) dismissFeedItem(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.opts.Store.DismissFeedItem(r.Context(), id); err != nil {
		writeErr(w, 400, err)
		return
	}
	writeJSON(w, 200, map[string]string{"id": id, "status": "DISMISSED"})
}
