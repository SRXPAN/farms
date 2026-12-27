package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/pipeline"
)

// studioSave is the body of PUT /api/studio/node/settings. Settings may hold any subset of the
// keys the GET returned for the same node: absent keys keep their stored value.
type studioSave struct {
	Type     string          `json:"type"`
	ID       string          `json:"id"`
	BrandID  string          `json:"brand_id"`
	Settings json.RawMessage `json:"settings"`
	Topic    string          `json:"topic,omitempty"`
	Variant  string          `json:"variant,omitempty"`
}

// Keys owned by each store. A key outside the node's list is rejected, so a typo never silently
// saves nothing.
var (
	studioKeys = map[string][]string{
		"sources": {"stock_search"},
		"scout":   {"shot_min_ms", "shot_max_ms", "hash_distance", "stock_search", "min_scene_sec", "filter_black", "vision_frames"},
		"script":  {"script_engine", "tone_preset", "custom_instruction", "angle_strictness"},
		"voice":   {"tts_engine", "voice_id", "voice_rate_pct", "vad_pause_ms", "vad_keep_pause_ms", "voice_lufs"},
		"render":  {"music_volume_pct", "ducking", "preview_video", "preview_voice", "safe_zone"},
	}
	policyKeys = map[string][]string{
		"script": {"target_duration_preset", "cta_rotation_mode", "auto_approve_policy"},
		"qc":     {"auto_approve_policy"},
	}
	editorKeys = map[string][]string{"qc": {"auto_editor"}, "script": {"use_feedback"}}
	mediaKeys  = map[string][]string{"voice": {"vad_trim"}, "render": {"music", "memes", "overlays"}}
	otherKeys  = map[string][]string{
		"sources": {"feeds", "poll_every_min", "max_donor_min", "auto_process_new"},
		"channel": {"max_posts_per_day", "posting_window_start", "posting_window_end", "cta_mode", "week_mask", "warmup_days"},
		"phone":   {"label", "geo_tag", "proxy_env_key", "wifi_proxy_host", "wifi_proxy_port"},
	}
)

func (s *Server) handleStudioSettings(w http.ResponseWriter, r *http.Request) {
	var req studioSave
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if req.Topic != "" && !models.IsValidSafeID(req.Topic) || req.Variant != "" && !models.IsValidSafeID(req.Variant) {
		writeErr(w, http.StatusBadRequest, errors.New("некоректний ідентифікатор"))
		return
	}
	if req.BrandID == "" && req.Type != "channel" && req.Type != "phone" {
		writeErr(w, http.StatusBadRequest, errors.New("виберіть бренд"))
		return
	}
	sc, err := s.studioScope(r.Context(), req.Type, req.ID, req.BrandID)
	if err == nil {
		err = s.saveStudio(r.Context(), sc, req.Settings, time.Now())
	}
	if err != nil {
		writeErr(w, studioStatus(err), err)
		return
	}
	s.feed.add("info", "Налаштування збережено: "+req.Type)
	out := studioNode{Type: sc.Type, ID: sc.ID, BrandID: sc.Brand.ID, Brands: []studioBrandRef{}, Caps: map[string]any{}}
	for _, b := range sc.Brands {
		out.Brands = append(out.Brands, studioBrandRef{b.ID, b.Name, b.Language, b.Status == "ACTIVE"})
	}
	if err := s.buildStudio(r.Context(), sc, req.Topic, req.Variant, &out); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// pick returns the subset of fields that belongs to one store, re-encoded for a typed decode.
func pick(fields map[string]json.RawMessage, keys []string) ([]byte, bool) {
	sub := map[string]json.RawMessage{}
	for _, k := range keys {
		if v, ok := fields[k]; ok {
			sub[k] = v
		}
	}
	raw, _ := json.Marshal(sub)
	return raw, len(sub) > 0
}

func (s *Server) saveStudio(ctx context.Context, sc studioScope, raw json.RawMessage, now time.Time) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return errors.New("settings має бути JSON-об’єктом")
	}
	t := sc.Type
	for k, value := range fields {
		if string(value) == "null" {
			return errors.New("порожнє значення налаштування")
		}
		if !(t == "voice" && slices.Contains(db.SpeechKeys, k)) && !slices.Contains(studioKeys[t], k) && !slices.Contains(policyKeys[t], k) && !slices.Contains(editorKeys[t], k) && !slices.Contains(mediaKeys[t], k) && !slices.Contains(otherKeys[t], k) {
			return fmt.Errorf("поле %q не належить ноді %s", k, t)
		}
	}
	if t == "phone" {
		return s.savePhone(ctx, sc.ID, fields, now)
	}
	if sc.Brand.ID == "" {
		return errors.New("спершу додайте бренд")
	}
	if t == "channel" {
		return s.saveChannel(ctx, sc.ID, fields, now)
	}
	if t == "voice" && (fields["voice_id"] != nil || fields["tts_engine"] != nil) {
		st, err := s.opts.Store.GetStudioBrand(ctx, sc.Brand.ID)
		if err != nil {
			return err
		}
		if err = json.Unmarshal(raw, &st); err != nil || !pipeline.VoiceChoice(s.opts.Root, sc.Brand.Language, st.TTSEngine, st.VoiceID) {
			return errors.New("голос недоступний для цієї мови або рушія")
		}
	}
	if t == "voice" && fields["guest_voice_id"] != nil {
		var id string
		if json.Unmarshal(fields["guest_voice_id"], &id) != nil || !pipeline.VoiceChoice(s.opts.Root, sc.Brand.Language, "", id) {
			return errors.New("другий голос недоступний для цієї мови")
		}
	}
	var patch db.StudioPatch
	if sub, ok := pick(fields, studioKeys[t]); ok {
		patch.Production = sub
	}
	if t == "voice" {
		if sub, ok := pick(fields, db.SpeechKeys); ok {
			patch.Speech = sub
		}
	}
	if sub, ok := pick(fields, policyKeys[t]); ok {
		patch.Policy = sub
	}
	if sub, ok := pick(fields, editorKeys[t]); ok {
		patch.Editor = sub
	}
	if sub, ok := pick(fields, mediaKeys[t]); ok && json.Unmarshal(sub, &patch.Media) != nil {
		return errors.New("перемикачі мають бути true або false")
	}
	if sub, ok := pick(fields, []string{"poll_every_min", "max_donor_min", "auto_process_new"}); ok {
		patch.Sources = sub
	}
	if raw, ok := fields["feeds"]; ok {
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&patch.Feeds) != nil {
			return errors.New("некоректні перемикачі стрічок")
		}
	}
	return s.opts.Store.ApplyStudioPatch(ctx, sc.Brand.ID, patch, now)
}

func (s *Server) saveChannel(ctx context.Context, accountID string, fields map[string]json.RawMessage, now time.Time) error {
	limits, ok := pick(fields, []string{"max_posts_per_day", "posting_window_start", "posting_window_end", "cta_mode"})
	if !ok {
		limits = nil
	}
	var extra struct {
		Mask   *string `json:"week_mask"`
		Warmup *int    `json:"warmup_days"`
	}
	sub, _ := pick(fields, []string{"week_mask", "warmup_days"})
	if err := json.Unmarshal(sub, &extra); err != nil {
		return errors.New("некоректна сітка годин або прогрів")
	}
	return s.opts.Store.ApplyStudioChannel(ctx, accountID, limits, extra.Mask, extra.Warmup, now)
}

func (s *Server) savePhone(ctx context.Context, deviceID string, fields map[string]json.RawMessage, now time.Time) error {
	dev, err := s.opts.Store.GetDevice(ctx, deviceID)
	if err != nil {
		return errNotFound("пристрій не знайдено")
	}
	upd := db.DeviceMetaUpdate{Label: dev.Label, GeoTag: dev.GeoTag, ProfileOverride: dev.ProfileOverride,
		ProxyEnvKey: dev.ProxyEnvKey, WiFiProxyHost: dev.WiFiProxyHost, WiFiProxyPort: dev.WiFiProxyPort}
	sub, _ := pick(fields, otherKeys["phone"])
	if err := json.Unmarshal(sub, &upd); err != nil {
		return errors.New("некоректні налаштування телефону")
	}
	_, err = s.opts.Store.UpdateDeviceMeta(ctx, dev.ID, upd, now)
	return err
}
