package server

import (
	"database/sql"
	"errors"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"farms/internal/biopage"
	"farms/internal/db"
	"farms/internal/events"
	"farms/internal/llm"
	"farms/internal/models"
	"farms/internal/replication"
	"farms/internal/sanity"
)

func (s *Server) f2Routes() {
	s.mux.HandleFunc("GET /api/replication/hits", s.handleReplicationHits)
	s.mux.HandleFunc("POST /api/replication/clone", s.handleReplicationClone)
	s.mux.HandleFunc("GET /api/brands/{id}/offers", s.handleBrandOffersList)
	s.mux.HandleFunc("POST /api/brands/{id}/offers", s.handleBrandOfferCreate)
	s.mux.HandleFunc("DELETE /api/brands/{id}/offers/{offer_id}", s.handleBrandOfferDelete)
	s.mux.HandleFunc("POST /api/brands/{id}/biopage/build", s.handleBrandBioPageBuild)
	s.mux.HandleFunc("POST /api/channels/{id}/biopage/build", s.handleChannelBioPageBuild)
	s.mux.HandleFunc("POST /api/devices/{id}/proxy", s.handleDeviceProxy)
}

func parseOptionalNonNegInt64(raw string, fallback int64) (int64, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback, nil
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || v < 0 {
		return 0, errors.New("очікується невід’ємне ціле число")
	}
	return v, nil
}

func (s *Server) handleReplicationHits(w http.ResponseWriter, r *http.Request) {
	min24, err := parseOptionalNonNegInt64(r.URL.Query().Get("min24"), 1)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	min48, err := parseOptionalNonNegInt64(r.URL.Query().Get("min48"), 1)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	hits, err := s.opts.Store.ListPublicHits(r.Context(), min24, min48, 20)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	reps, err := s.opts.Store.ListReplications(r.Context(), 20)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"hits":         nonNil(hits),
		"replications": nonNil(reps),
	})
}

func (s *Server) handleReplicationClone(w http.ResponseWriter, r *http.Request) {
	var body struct {
		SourcePublicationID string `json:"source_publication_id"`
		TargetBrandID       string `json:"target_brand_id"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	body.SourcePublicationID = strings.TrimSpace(body.SourcePublicationID)
	body.TargetBrandID = strings.TrimSpace(body.TargetBrandID)
	if !models.IsValidSafeID(body.SourcePublicationID) || !models.IsValidSafeID(body.TargetBrandID) {
		writeErr(w, http.StatusBadRequest, errors.New("некоректний source_publication_id або target_brand_id"))
		return
	}
	opts, err := s.passOptions(false, false)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	gate, _ := sanity.LoadDir(filepath.Join(s.opts.Root, "config"))
	redactor := events.NewRedactor(opts.Config.SecretValues()...)
	cache := llm.NewCache(filepath.Join(s.opts.Root, "data", "cache"))
	client := llm.NewClient(opts.Config, cache, redactor).WithLedger(s.opts.Store).WithLogger(s.opts.Logger)

	svc := replication.Service{
		Root:   s.opts.Root,
		Store:  s.opts.Store,
		LLM:    client,
		Sanity: gate,
	}
	res, err := svc.ClonePublication(r.Context(), body.SourcePublicationID, body.TargetBrandID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	status := http.StatusCreated
	if res.Reused {
		status = http.StatusOK
	} else {
		s.feed.add("info", "Хіт клоновано -> "+res.TargetVariantID)
	}
	writeJSON(w, status, res)
}

func (s *Server) handleBrandOffersList(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !models.IsValidSafeID(id) {
		writeErr(w, http.StatusBadRequest, errors.New("некоректний brand_id"))
		return
	}
	list, err := s.opts.Store.ListBrandOffers(r.Context(), id, false)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"offers": nonNil(list)})
}

func (s *Server) handleBrandOfferCreate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !models.IsValidSafeID(id) {
		writeErr(w, http.StatusBadRequest, errors.New("некоректний brand_id"))
		return
	}
	var body struct {
		Title       string `json:"title"`
		Description string `json:"description"`
		URL         string `json:"url"`
		Badge       string `json:"badge"`
		SortOrder   int    `json:"sort_order"`
		Active      *bool  `json:"active"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	active := true
	if body.Active != nil {
		active = *body.Active
	}
	offer, err := s.opts.Store.AddBrandOffer(r.Context(), db.BrandOffer{
		BrandID:     id,
		Title:       body.Title,
		Description: body.Description,
		URL:         body.URL,
		Badge:       body.Badge,
		SortOrder:   body.SortOrder,
		Active:      active,
	}, time.Now())
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.feed.add("info", "Додано Bio-офер «"+offer.Title+"»")
	writeJSON(w, http.StatusCreated, offer)
}

func (s *Server) handleBrandOfferDelete(w http.ResponseWriter, r *http.Request) {
	brandID := r.PathValue("id")
	offerID := r.PathValue("offer_id")
	if !models.IsValidSafeID(brandID) || !models.IsValidSafeID(offerID) {
		writeErr(w, http.StatusBadRequest, errors.New("некоректний ідентифікатор"))
		return
	}
	err := s.opts.Store.DeleteBrandOffer(r.Context(), offerID)
	if errors.Is(err, sql.ErrNoRows) {
		writeErr(w, http.StatusNotFound, errors.New("офер не знайдено"))
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"deleted": offerID})
}

func (s *Server) handleBrandBioPageBuild(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !models.IsValidSafeID(id) {
		writeErr(w, http.StatusBadRequest, errors.New("некоректний brand_id"))
		return
	}
	res, err := biopage.Build(r.Context(), s.opts.Store, s.opts.Root, id)
	if errors.Is(err, sql.ErrNoRows) {
		writeErr(w, http.StatusNotFound, errors.New("бренд не знайдено"))
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.feed.add("info", "Зібрано Bio-сторінку для "+res.BrandSlug)
	writeJSON(w, http.StatusOK, map[string]any{
		"brand_id":       res.BrandID,
		"brand_slug":     res.BrandSlug,
		"path":           res.Path,
		"offers_count":   res.OffersCount,
		"channels_built": res.ChannelsBuilt,
	})
}

func (s *Server) handleChannelBioPageBuild(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !models.IsValidSafeID(id) {
		writeErr(w, http.StatusBadRequest, errors.New("некоректний account_id"))
		return
	}
	res, err := biopage.BuildChannel(r.Context(), s.opts.Store, s.opts.Root, id)
	if errors.Is(err, sql.ErrNoRows) {
		writeErr(w, http.StatusNotFound, errors.New("канал не знайдено"))
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.feed.add("info", "Зібрано Bio-сторінку каналу "+res.Handle)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDeviceProxy(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !models.IsValidSafeID(id) {
		writeErr(w, http.StatusBadRequest, errors.New("некоректний device_id"))
		return
	}
	var body struct {
		Action string `json:"action"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if body.Action != "apply" && body.Action != "clear" {
		writeErr(w, http.StatusBadRequest, errors.New("action має бути apply або clear"))
		return
	}
	dev, err := s.deviceService().SetDeviceWiFiProxy(r.Context(), id, body.Action == "apply")
	if errors.Is(err, sql.ErrNoRows) {
		writeErr(w, http.StatusNotFound, errors.New("пристрій не знайдено"))
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if body.Action == "apply" {
		s.feed.add("info", "Wi-Fi Proxy увімкнено для "+dev.Label)
	} else {
		s.feed.add("info", "Wi-Fi Proxy вимкнено для "+dev.Label)
	}
	writeJSON(w, http.StatusOK, dev)
}
