package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"farms/internal/db"
	"farms/internal/monetize"
)

func (s *Server) handleBrands(w http.ResponseWriter, r *http.Request) {
	brands, err := s.opts.Store.ListBrands(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	policies, err := s.opts.Store.BrandPolicies(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	views := make([]brandView, len(brands))
	for i, b := range brands {
		views[i] = brandView{b, policies[b.ID]}
	}
	writeJSON(w, http.StatusOK, views)
}

type brandForm struct {
	Slug          string `json:"slug"`
	Name          string `json:"name"`
	Niche         string `json:"niche"`
	Language      string `json:"language"`
	MarketCountry string `json:"market_country"`
	Timezone      string `json:"target_timezone"`
	Persona       string `json:"persona_prompt"`
	CTAText       string `json:"cta_text"`
	OfferURL      string `json:"offer_url"`
	AutoApprove   bool   `json:"auto_approve"`
	Instruction   string `json:"custom_instruction"` // standing rules of the brand for every script
	monetize.Policy
}

// handleBrandCreate mirrors `factory brand add`. Without a slug the code is made of the name.
func (s *Server) handleBrandCreate(w http.ResponseWriter, r *http.Request) {
	var f brandForm
	if err := decodeJSON(r, &f); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := db.CheckBrandName(f.Name); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	policy := withDefaults(f.Policy, f.AutoApprove)
	if err := policy.Validate(false); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	rules, _ := json.Marshal(map[string]string{"custom_instruction": f.Instruction})
	if studio := db.DefaultStudioBrand(); json.Unmarshal(rules, &studio) != nil || studio.Validate() != nil {
		writeErr(w, http.StatusBadRequest, errors.New("правила бренду мають бути не довшими за 400 символів"))
		return
	}
	tz := strings.TrimSpace(f.Timezone)
	if tz == "" {
		tz = "UTC"
	}
	if _, err := time.LoadLocation(tz); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("немає часового поясу «"+tz+"». Приклад: Europe/Kyiv"))
		return
	}
	create := s.opts.Store.CreateBrand
	if strings.TrimSpace(f.Slug) == "" {
		create = s.opts.Store.CreateNamedBrand
	}
	b, err := create(r.Context(), db.Brand{
		Slug: f.Slug, Name: f.Name, Niche: f.Niche, Language: f.Language, MarketCountry: f.MarketCountry,
		TargetTimezone: tz, PersonaPrompt: f.Persona, CTAText: f.CTAText, OfferURL: f.OfferURL,
		TemplateID: "default", AutoApprove: policy.Approve == monetize.ApproveQC,
	}, time.Now())
	if err == nil {
		err = s.opts.Store.SetBrandPolicy(r.Context(), b.ID, policy, time.Now())
	}
	if err == nil && strings.TrimSpace(f.Instruction) != "" {
		err = s.opts.Store.ApplyStudioPatch(r.Context(), b.ID, db.StudioPatch{Production: rules}, time.Now())
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.feed.add("info", "Створено бренд "+b.ID+" ("+b.Language+")")
	writeJSON(w, http.StatusCreated, b)
}

// handleBrandStatus pauses or resumes a brand ({"status":"PAUSED"|"ACTIVE"}).
func (s *Server) handleBrandStatus(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Status string `json:"status"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if body.Status != "ACTIVE" && body.Status != "PAUSED" {
		writeErr(w, http.StatusBadRequest, errors.New("status має бути ACTIVE або PAUSED"))
		return
	}
	if err := s.opts.Store.SetBrandStatus(r.Context(), r.PathValue("id"), body.Status, time.Now()); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": body.Status})
}

func (s *Server) handleAccounts(w http.ResponseWriter, r *http.Request) {
	accs, err := s.opts.Store.PublisherAccounts(r.Context(), r.URL.Query().Get("brand_id"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, nonNil(accs))
}

type accountForm struct {
	db.PublisherSettings
	BrandID        string `json:"brand_id"`
	Platform       string `json:"platform"`
	Handle         string `json:"handle"`
	MaxPostsPerDay int    `json:"max_posts_per_day"`
	WindowStart    string `json:"posting_window_start"`
	WindowEnd      string `json:"posting_window_end"`
	CTAMode        string `json:"cta_mode"`
}

// New accounts always start with a safe manual configuration.
func (s *Server) handleAccountCreate(w http.ResponseWriter, r *http.Request) {
	var f accountForm
	if err := decodeJSON(r, &f); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := f.PublisherSettings.Validate(f.Platform); err != nil {
		writeErr(w, 400, err)
		return
	}
	if f.Mode != "manual_outbox" {
		lock, err := db.AcquireDaemonLock(s.opts.LockPath)
		if err != nil {
			writeErr(w, 409, err)
			return
		}
		defer lock.Release()
	}
	cta := f.CTAMode
	if cta == "" {
		cta = "bio_link"
	}
	acc, err := s.opts.Store.RegisterAccount(r.Context(), db.PlatformAccount{
		BrandID: f.BrandID, Platform: f.Platform, Handle: f.Handle, ExecutionMode: "manual_outbox",
		MaxPostsPerDay: f.MaxPostsPerDay, PostingWindowStart: f.WindowStart, PostingWindowEnd: f.WindowEnd, CTAMode: cta,
	}, time.Now())
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.feed.add("info", "Створено акаунт "+acc.ID+" ("+acc.Platform+" "+acc.Handle+")")
	if f.Mode != "manual_outbox" {
		if err = s.opts.Store.ConfigurePublisher(r.Context(), acc.ID, f.PublisherSettings); err != nil {
			writeErr(w, 400, err)
			return
		}
	}
	writeJSON(w, http.StatusCreated, acc)
}

// handleAccountAction applies pause | resume | ban to an account.
func (s *Server) handleAccountAction(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Action string `json:"action"`
		Reason string `json:"reason"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if body.Action == "ban" {
		// One ban for every entry point (0025): the channel stops and keeps its slots; nothing moves
		// to another phone. The replacement is the «Змінити / Після бану» form.
		res, err := s.opts.Store.MarkChannelBanned(r.Context(), r.PathValue("id"), body.Reason, time.Now())
		if err != nil {
			writeErr(w, missionStatus(err), err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"status": "BANNED", "rebound_publications": 0, "waiting": res.Waiting})
		return
	}
	status, rebound, err := s.opts.Store.SetAccountAction(r.Context(), r.PathValue("id"), body.Action, time.Now())
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": status, "rebound_publications": rebound})
}

// nonNil keeps JSON arrays as [] instead of null for the frontend.
func nonNil[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}
