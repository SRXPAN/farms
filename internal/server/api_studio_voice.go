package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"

	"farms/internal/audioassets"
	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/pipeline"
	"farms/internal/speech"
)

func (s *Server) studioVoiceRoutes() {
	s.mux.HandleFunc("POST /api/studio/voice/plan", s.handleVoicePlan)
	s.mux.HandleFunc("POST /api/studio/voice/say", s.handleVoiceSay)
	s.mux.HandleFunc("POST /api/studio/remount", s.handleRemount)
	s.mux.HandleFunc("POST /api/studio/captions", s.handleCaptionCheck)
	s.mux.HandleFunc("POST /api/builtin-sound", s.handleBuiltinSound)
}

// saidWord is a word the voice reads otherwise than the screen shows it.
type saidWord struct {
	Screen string `json:"screen"`
	Say    string `json:"say"`
}

func saidWords(tokens []speech.Token) []saidWord {
	out := []saidWord{}
	for _, t := range tokens {
		if t.Changed() {
			out = append(out, saidWord{t.Screen, t.Say})
		}
	}
	return out
}

// voiceDraft merges the unsaved settings of the voice studio over the saved ones.
func (s *Server) voiceDraft(ctx context.Context, brand db.Brand, raw json.RawMessage) (pipeline.VoiceDraft, error) {
	var d pipeline.VoiceDraft
	var err error
	if d.Studio, err = s.opts.Store.GetStudioBrand(ctx, brand.ID); err != nil {
		return d, err
	}
	if d.Speech, err = s.opts.Store.GetSpeechStyle(ctx, brand.ID); err != nil {
		return d, err
	}
	media, err := s.opts.Store.GetBrandMediaSettings(ctx, brand.ID)
	if err != nil {
		return d, err
	}
	d.VADTrim = media.VADTrim
	if len(raw) == 0 {
		return d, nil
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return d, errors.New("некоректні налаштування озвучки")
	}
	if sub, ok := pick(fields, studioKeys["voice"]); ok && json.Unmarshal(sub, &d.Studio) != nil {
		return d, errors.New("некоректні налаштування озвучки")
	}
	if sub, ok := pick(fields, []string{"vad_trim"}); ok {
		var trim struct {
			On bool `json:"vad_trim"`
		}
		if json.Unmarshal(sub, &trim) != nil {
			return d, errors.New("некоректні налаштування озвучки")
		}
		d.VADTrim = trim.On
	}
	if sub, ok := pick(fields, db.SpeechKeys); ok {
		if d.Speech, err = d.Speech.With(sub); err != nil {
			return d, err
		}
	}
	if err = d.Studio.Validate(); err == nil && !pipeline.VoiceChoice(s.opts.Root, brand.Language, d.Studio.TTSEngine, d.Studio.VoiceID) {
		err = errors.New("голос недоступний для цієї мови або рушія")
	}
	if err == nil && !pipeline.VoiceChoice(s.opts.Root, brand.Language, "", d.Speech.GuestVoiceID) {
		err = errors.New("другий голос недоступний для цієї мови")
	}
	return d, err
}

// handleVoicePlan shows the lines of a video and what the settings on the screen would record again.
func (s *Server) handleVoicePlan(w http.ResponseWriter, r *http.Request) {
	var body struct {
		VariantID string          `json:"variant_id"`
		Settings  json.RawMessage `json:"settings"`
	}
	if decodeJSON(r, &body) != nil || !models.IsValidSafeID(body.VariantID) {
		invalid(w)
		return
	}
	v, err := s.opts.Store.GetVariantView(r.Context(), body.VariantID)
	if err != nil {
		writeErr(w, http.StatusNotFound, errors.New("відео не знайдено"))
		return
	}
	brand, err := s.opts.Store.GetBrandByID(r.Context(), v.BrandID)
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	draft, err := s.voiceDraft(r.Context(), brand, body.Settings)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	cfg, err := s.loadConfig()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	view, err := pipeline.OpenVoice(r.Context(), s.opts.Store, s.opts.Root, cfg, v.ID, draft)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleVoiceSay shows how a phrase is read with an unsaved dictionary. No engine is started.
func (s *Server) handleVoiceSay(w http.ResponseWriter, r *http.Request) {
	var body struct {
		BrandID string         `json:"brand_id"`
		Text    string         `json:"text"`
		Dict    []speech.Entry `json:"pronunciation"`
	}
	if decodeJSON(r, &body) != nil || !models.IsValidSafeID(body.BrandID) || len([]rune(body.Text)) > 600 {
		invalid(w)
		return
	}
	brand, err := s.opts.Store.GetBrandByID(r.Context(), body.BrandID)
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	dict, err := speech.CheckDict(body.Dict)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	tokens := speech.Plan(body.Text, brand.Language, dict)
	writeJSON(w, http.StatusOK, map[string]any{"say": speech.Say(tokens), "said": saidWords(tokens)})
}

// handleRemount makes a finished video again from the same text: the voice of unchanged lines is reused and
// the quality check starts anew.
func (s *Server) handleRemount(w http.ResponseWriter, r *http.Request) {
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
		writeErr(w, http.StatusNotFound, errors.New("відео не знайдено"))
		return
	}
	if body.Revision == "" || pipeline.RemountRevision(v) != body.Revision {
		writeErr(w, http.StatusConflict, pipeline.ErrScriptChanged)
		return
	}
	opts, err := s.passOptions(true, false)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	snap, err := s.startJob("Кадрівка "+v.ID, false, func(ctx context.Context) (*pipeline.RunSummary, string, error) {
		sum, err := pipeline.Remount(ctx, opts, v.ID, body.Revision)
		return &sum, runMessage(sum), err
	})
	respondJob(w, snap, err)
}

// handleCaptionCheck measures the subtitles of a finished voice with a font and a size that are not saved yet.
func (s *Server) handleCaptionCheck(w http.ResponseWriter, r *http.Request) {
	var body struct {
		VariantID string `json:"variant_id"`
		Font      string `json:"sub_font"`
		Size      int    `json:"sub_size"`
	}
	if decodeJSON(r, &body) != nil || !models.IsValidSafeID(body.VariantID) || body.Size < 36 || body.Size > 96 || len(body.Font) > 64 {
		invalid(w)
		return
	}
	payload, err := pipeline.CaptionOrder(r.Context(), s.opts.Store, s.opts.Root, body.VariantID, body.Font, body.Size)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	work, err := os.MkdirTemp(filepath.Join(s.opts.Root, "temp"), "captions_")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, errors.New("титри не виміряно"))
		return
	}
	defer os.RemoveAll(work)
	out, err := s.runLocal(r.Context(), models.StageRenderer, []string{"renderer", "ffmpeg_stable_ts"}, body.VariantID, work, payload)
	if err != nil || out.Result == nil || !out.Result.OK {
		writeErr(w, http.StatusUnprocessableEntity, errors.New("титри не виміряно: спробуйте ще раз"))
		return
	}
	writeJSON(w, http.StatusOK, out.Result.Data["captions"])
}

// handleBuiltinSound puts the generated transition next to the files of the owner. It waits for the same
// confirmation as any other sound.
func (s *Server) handleBuiltinSound(w http.ResponseWriter, _ *http.Request) {
	name, err := audioassets.AddBuiltin(s.opts.Root)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, errors.New("звук не збережено"))
		return
	}
	s.invalidateStorage()
	writeJSON(w, http.StatusCreated, map[string]string{"name": name, "kind": "sfx"})
}
