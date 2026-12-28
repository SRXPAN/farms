package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/monetize"
	"farms/internal/pipeline"
)

// The node «Сценарій» has one state for the card, the inspector and the studio: what is being written
// now and which drafts wait for their author.

func (s *Server) scriptRoutes() {
	s.mux.HandleFunc("GET /api/script/state", s.handleScriptState)
	s.mux.HandleFunc("POST /api/sources/{id}/draft", s.handleDonorDraft)
	s.mux.HandleFunc("PUT /api/studio/script/hook", s.handleScriptHook)
	s.mux.HandleFunc("POST /api/studio/script/rewrite", s.handleScriptRewrite)
	s.mux.HandleFunc("POST /api/studio/script/approve", s.handleScriptApprove)
	s.mux.HandleFunc("POST /api/studio/script/restore", s.handleScriptRestore)
}

type scriptDraftView struct {
	VariantID  string `json:"variant_id"`
	Hook       string `json:"hook"`
	Angle      string `json:"angle"`
	SourceType string `json:"source_type"` // topic | donor
	Source     string `json:"source_title"`
	TopicID    string `json:"topic_id,omitempty"`
	SourceID   string `json:"source_id,omitempty"`
	Sec        int    `json:"sec"` // the ordered length, for a donor the length of its fragment
	UpdatedAt  string `json:"updated_at"`
}

type scriptBrandState struct {
	FormatSec   int               `json:"format_sec"`
	DraftsCount int               `json:"drafts_count"`
	Drafts      []scriptDraftView `json:"drafts"`
	Last        *scriptDraftView  `json:"last"` // the newest text, a draft or not
}

type scriptState struct {
	Active *pipeline.ScriptJob         `json:"active_job"`
	Brands map[string]scriptBrandState `json:"brands"`
	// MinShots is what one text of each length needs before the model is called.
	MinShots map[string]int `json:"min_shots"`
	Genres   []genreView    `json:"genres"`
}

// presetSec is the length as the operator names it, not the target of the prompt.
func presetSec(id string) int {
	if monetize.PresetFor(id).ID == monetize.Rewards70 {
		return 70
	}
	return 40
}

func draftView(d db.ScriptDraft) scriptDraftView {
	var raw struct {
		Hook  string `json:"hook_text"`
		Angle string `json:"angle_title"`
		Size  struct {
			Led bool `json:"by_content"`
			Sec int  `json:"sec"`
		} `json:"length"`
	}
	_ = json.Unmarshal([]byte(d.Script), &raw)
	v := scriptDraftView{VariantID: d.VariantID, Hook: strings.TrimSpace(raw.Hook), Angle: strings.TrimSpace(raw.Angle), UpdatedAt: d.UpdatedAt,
		SourceType: "donor", Source: d.SourceTitle, SourceID: d.SourceID, Sec: int((d.EndMs - d.StartMs + 500) / 1000)}
	if d.Origin == db.TopicOrigin {
		v.SourceType, v.SourceID, v.TopicID = "topic", "", d.ExternalID
		v.Source, v.Sec = strings.TrimPrefix(d.SourceTitle, "Тема: "), presetSec(d.Preset)
		if raw.Size.Led {
			v.Sec = raw.Size.Sec
		}
	}
	return v
}

func (s *Server) activeScript(ctx context.Context) (*pipeline.ScriptJob, error) {
	if job := pipeline.ActiveScript(s.opts.Store); job != nil {
		return job, nil
	}
	work, err := s.opts.Store.ScriptInFlight(ctx, time.Now())
	if err != nil || work == nil {
		return nil, err
	}
	return pipeline.ScriptJobOf(*work), nil
}

func (s *Server) scriptState(ctx context.Context) (scriptState, error) {
	out := scriptState{Brands: map[string]scriptBrandState{}, MinShots: map[string]int{}, Genres: genreViews()}
	for _, id := range []string{monetize.Short40, monetize.Rewards70} {
		out.MinShots[id] = monetize.PresetFor(id).MinShots
	}
	var err error
	if out.Active, err = s.activeScript(ctx); err != nil {
		return out, err
	}
	brands, err := s.opts.Store.ListBrands(ctx)
	if err != nil {
		return out, err
	}
	drafts, err := s.opts.Store.ScriptDrafts(ctx)
	if err != nil {
		return out, err
	}
	last, err := s.opts.Store.LastScripts(ctx)
	if err != nil {
		return out, err
	}
	for _, b := range brands {
		policy, err := s.opts.Store.PolicyFor(ctx, b.ID, "")
		if err != nil {
			return out, err
		}
		st := scriptBrandState{FormatSec: presetSec(policy.Preset), Drafts: []scriptDraftView{}}
		for _, d := range drafts {
			if d.BrandID == b.ID {
				st.Drafts = append(st.Drafts, draftView(d))
			}
		}
		st.DraftsCount = len(st.Drafts)
		for _, d := range last {
			if d.BrandID == b.ID {
				v := draftView(d)
				st.Last = &v
			}
		}
		out.Brands[b.ID] = st
	}
	return out, nil
}

func (s *Server) handleScriptState(w http.ResponseWriter, r *http.Request) {
	state, err := s.scriptState(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, errors.New("стан сценаріїв недоступний"))
		return
	}
	writeJSON(w, http.StatusOK, state)
}

// handleDonorDraft writes a text for the best unused fragment of an imported video.
func (s *Server) handleDonorDraft(w http.ResponseWriter, r *http.Request) {
	var body struct {
		BrandID string `json:"brand_id"`
	}
	id := r.PathValue("id")
	if decodeJSON(r, &body) != nil || !models.IsValidSafeID(id) || !models.IsValidSafeID(body.BrandID) {
		invalid(w)
		return
	}
	brand, err := s.opts.Store.GetBrandByID(r.Context(), body.BrandID)
	if err != nil {
		writeErr(w, http.StatusNotFound, errors.New("бренд не знайдено"))
		return
	}
	donors, err := pipeline.ReadyDonors(r.Context(), s.opts.Store, brand)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	var donor *pipeline.Donor
	for i := range donors {
		if donors[i].ID == id {
			donor = &donors[i]
		}
	}
	if donor == nil {
		writeErr(w, http.StatusNotFound, errors.New("відео ще не готове або не підходить бренду за мовою"))
		return
	}
	if donor.FreeClips == 0 {
		writeErr(w, http.StatusConflict, pipeline.ErrNoFreeClip)
		return
	}
	opts, err := s.passOptions(true, false)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	snap, err := s.startJob("Draft «"+donor.Title+"»", false, func(ctx context.Context) (*pipeline.RunSummary, string, error) {
		_, err := pipeline.DraftDonor(ctx, opts, id, brand.ID)
		return nil, "Текст готовий", err
	})
	respondJob(w, snap, err)
}

func (s *Server) handleScriptHook(w http.ResponseWriter, r *http.Request) {
	var body struct {
		VariantID string  `json:"variant_id"`
		Revision  string  `json:"revision"`
		Hook      string  `json:"hook_text"`
		Caption   *string `json:"caption_text"`
	}
	if decodeJSON(r, &body) != nil || !models.IsValidSafeID(body.VariantID) || strings.TrimSpace(body.Hook) == "" {
		invalid(w)
		return
	}
	if err := pipeline.SaveHook(r.Context(), s.opts.Store, s.opts.Root, body.VariantID, body.Revision, body.Hook, body.Caption, time.Now()); err != nil {
		writeErr(w, scriptStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"variant_id": body.VariantID})
}

func scriptStatus(err error) int {
	if errors.Is(err, pipeline.ErrScriptChanged) {
		return http.StatusConflict
	}
	return http.StatusBadRequest
}

// handleScriptRewrite answers with a suggestion. Nothing is saved until the author presses save.
func (s *Server) handleScriptRewrite(w http.ResponseWriter, r *http.Request) {
	var body pipeline.RewriteOrder
	if decodeJSON(r, &body) != nil || !models.IsValidSafeID(body.VariantID) || len([]rune(body.Current)) > 1500 {
		invalid(w)
		return
	}
	if s.run.isRunning() {
		respondJob(w, runSnapshot{}, errors.New("busy"))
		return
	}
	opts, err := s.passOptions(true, false)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	text, err := pipeline.RewritePart(ctx, opts, body)
	if err != nil {
		writeErr(w, scriptStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"text": text})
}

// handleScriptApprove sends one approved text to the voice, the montage and the quality check.
func (s *Server) handleScriptApprove(w http.ResponseWriter, r *http.Request) {
	var body struct {
		VariantID string `json:"variant_id"`
		Revision  string `json:"revision"`
	}
	if decodeJSON(r, &body) != nil || !models.IsValidSafeID(body.VariantID) {
		invalid(w)
		return
	}
	v, err := s.opts.Store.GetVariantView(r.Context(), body.VariantID)
	if err != nil {
		writeErr(w, http.StatusNotFound, errors.New("сценарій не знайдено"))
		return
	}
	if !v.StoryboardHold || body.Revision == "" || pipeline.DraftRevision(v) != body.Revision {
		writeErr(w, http.StatusConflict, pipeline.ErrScriptChanged)
		return
	}
	opts, err := s.optionsFor(v.ScriptJSON)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	snap, err := s.startJob("Кадрівка "+v.ID, false, func(ctx context.Context) (*pipeline.RunSummary, string, error) {
		sum, err := pipeline.ApproveDraft(ctx, opts, v.ID, body.Revision)
		return &sum, runMessage(sum), err
	})
	respondJob(w, snap, err)
}
