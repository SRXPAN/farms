package server

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/monetize"
	"farms/internal/pipeline"
)

type topicView struct {
	db.Topic
	BrandName         string `json:"brand_name"`
	Geo               string `json:"geo"`
	StoriesCount      int    `json:"stories_count"`
	FormatLabel       string `json:"format_label"`
	AutopilotPerDay   int    `json:"autopilot_per_day"`
	AutopilotMinStock int    `json:"autopilot_min_stock"`
	CleanShotsCount   int    `json:"clean_shots_count"`
	SearchQueries     string `json:"search_queries"`
}

func topicGeoFrom(brand db.Brand, lang string) string {
	if c := strings.ToUpper(strings.TrimSpace(brand.MarketCountry)); c != "" {
		return c
	}
	l := strings.TrimSpace(lang)
	if l == "" {
		l = strings.TrimSpace(brand.Language)
	}
	known := map[string]string{
		"en-US": "US", "en-GB": "UK", "de-DE": "DE", "fr-FR": "FR",
		"uk-UA": "UA", "es-ES": "ES", "pl-PL": "PL", "pt-BR": "BR", "ja-JP": "JP",
	}
	if code, ok := known[l]; ok {
		return code
	}
	parts := strings.FieldsFunc(l, func(r rune) bool { return r == '-' || r == '_' })
	if len(parts) >= 2 {
		return strings.ToUpper(parts[1])
	}
	if len(parts) == 1 && parts[0] != "" {
		return strings.ToUpper(parts[0])
	}
	return ""
}

func buildTopicView(t db.Topic, brand db.Brand, bp db.BrandPolicy) topicView {
	preset := strings.TrimSpace(t.Preset)
	if preset == "" {
		preset = strings.TrimSpace(bp.Preset)
	}
	format := "40 с"
	if preset == monetize.Rewards70 {
		format = "70 с"
	}
	return topicView{
		Topic:             t,
		BrandName:         brand.Name,
		Geo:               topicGeoFrom(brand, t.Language),
		StoriesCount:      t.AnglesUsed,
		FormatLabel:       format,
		AutopilotPerDay:   t.PostsPerDay,
		AutopilotMinStock: t.MinCleanShots,
		CleanShotsCount:   t.ShotsClean,
		SearchQueries:     strings.Join(t.SearchModifiers, ", "),
	}
}

func (s *Server) topicViews(ctx context.Context, list []db.Topic) []topicView {
	brands := map[string]db.Brand{}
	if all, err := s.opts.Store.ListBrands(ctx); err == nil {
		for _, b := range all {
			brands[b.ID] = b
		}
	}
	policies, _ := s.opts.Store.BrandPolicies(ctx)
	out := make([]topicView, len(list))
	for i, t := range list {
		out[i] = buildTopicView(t, brands[t.BrandID], policies[t.BrandID])
	}
	return out
}

func splitSearchQueries(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '\n' || r == '\r'
	})
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func (s *Server) handleTopicUpdate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !models.IsValidSafeID(id) {
		invalid(w)
		return
	}
	var body struct {
		Query             *string   `json:"query"`
		SearchModifiers   *[]string `json:"search_modifiers"`
		SearchQueries     *string   `json:"search_queries"`
		AngleBrief        *string   `json:"angle_brief"`
		AutopilotEnabled  *bool     `json:"autopilot_enabled"`
		PostsPerDay       *int      `json:"posts_per_day"`
		AutopilotPerDay   *int      `json:"autopilot_per_day"`
		MinCleanShots     *int      `json:"min_clean_shots"`
		AutopilotMinStock *int      `json:"autopilot_min_stock"`
		ShareFootage      *bool     `json:"share_footage"`
		Genre             *string   `json:"genre"`
	}
	if err := decodeJSON(r, &body); err != nil {
		invalid(w)
		return
	}
	if body.Genre != nil {
		if err := pipeline.CheckOrder(r.Context(), s.opts.Store, id, pipeline.StoryOrder{Genre: *body.Genre}); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
	}
	cur, err := s.opts.Store.GetTopic(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	patch := db.TopicPatch{Query: body.Query, SearchModifiers: body.SearchModifiers, AngleBrief: body.AngleBrief}
	if patch.SearchModifiers == nil && body.SearchQueries != nil {
		mods := splitSearchQueries(*body.SearchQueries)
		patch.SearchModifiers = &mods
	}
	updated, err := s.opts.Store.UpdateTopicDetails(r.Context(), id, patch, time.Now())
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if body.Genre != nil {
		if err := s.opts.Store.SetTopicGenre(r.Context(), id, *body.Genre); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		updated.Genre = *body.Genre
	}
	autoOn := cur.AutopilotEnabled
	posts := cur.PostsPerDay
	minShots := cur.MinCleanShots
	share := cur.ShareFootage
	autoChanged := false
	if body.AutopilotEnabled != nil {
		autoOn, autoChanged = *body.AutopilotEnabled, true
	}
	if body.PostsPerDay != nil {
		posts, autoChanged = *body.PostsPerDay, true
	} else if body.AutopilotPerDay != nil {
		posts, autoChanged = *body.AutopilotPerDay, true
	}
	if body.MinCleanShots != nil {
		minShots, autoChanged = *body.MinCleanShots, true
	} else if body.AutopilotMinStock != nil {
		minShots, autoChanged = *body.AutopilotMinStock, true
	}
	if body.ShareFootage != nil {
		share, autoChanged = *body.ShareFootage, true
	}
	if autoChanged {
		if posts < 1 || posts > 20 || minShots < 1 || minShots > 500 {
			writeErr(w, http.StatusBadRequest, errors.New("некоректні межі автопілоту теми"))
			return
		}
		if err := s.opts.Store.SetAutoTopic(r.Context(), id, autoOn, posts, minShots, share); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		updated, err = s.opts.Store.GetTopic(r.Context(), id)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
	}
	brand, _ := s.opts.Store.GetBrandByID(r.Context(), updated.BrandID)
	policies, _ := s.opts.Store.BrandPolicies(r.Context())
	writeJSON(w, http.StatusOK, buildTopicView(updated, brand, policies[updated.BrandID]))
}
