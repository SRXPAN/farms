package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"

	"farms/internal/db"
	"farms/internal/monetize"
	"farms/internal/pipeline"
	"farms/internal/toolchain"
)

// ---------- sources ----------

type studioFeed struct {
	db.BrandFeed
	Today int `json:"today"`
	Total int `json:"total"`
}

type feedSwitch struct {
	Active    bool `json:"active"`
	AutoDraft bool `json:"auto_draft"`
}

func (s *Server) studioSources(ctx context.Context, sc studioScope, out *studioNode) error {
	st, err := s.opts.Store.GetStudioBrand(ctx, sc.Brand.ID)
	if err != nil {
		return err
	}
	all, err := s.opts.Store.ListBrandFeeds(ctx)
	if err != nil {
		return err
	}
	var items []db.FeedItem
	if sc.Brand.ID != "" {
		if items, err = s.opts.Store.ListFeedItems(ctx, sc.Brand.ID, 24); err != nil {
			return err
		}
	}
	midnight := localMidnight(sc.Brand.TargetTimezone)
	counts, err := s.opts.Store.StudioFeedCounts(ctx, sc.Brand.ID, midnight)
	if err != nil {
		return err
	}
	feeds, switches := []studioFeed{}, map[string]feedSwitch{}
	for _, f := range all {
		if f.BrandID != sc.Brand.ID {
			continue
		}
		feeds = append(feeds, studioFeed{BrandFeed: f, Total: counts[f.ID][0], Today: counts[f.ID][1]})
		switches[f.ID] = feedSwitch{f.Status == "ACTIVE", f.AutoDraft}
	}
	fresh := []db.FeedItem{}
	for _, it := range items {
		if it.Status != "DISMISSED" && len(fresh) < 24 {
			fresh = append(fresh, it)
		}
	}
	cfg, _ := s.loadConfig()
	allSources, _ := s.opts.Store.ListSources(ctx)
	queue := []db.Source{}
	for _, src := range allSources {
		if src.OriginPlatform != db.TopicOrigin && len(queue) < 40 {
			queue = append(queue, src)
		}
	}
	out.Settings = map[string]any{"stock_search": st.StockSearch, "feeds": switches}
	out.Caps = map[string]any{
		"stocks": map[string]bool{
			"pexels":  secretSet(cfg.LookupSecret("PEXELS_API_KEY")),
			"pixabay": secretSet(cfg.LookupSecret("PIXABAY_API_KEY")),
			"bgutil":  secretSet(cfg.LookupSecret("YTDLP_POT_PROVIDER_URL")),
		},
	}
	out.Input = map[string]any{"feeds": feeds, "since": midnight}
	out.Output = map[string]any{"items": fresh, "sources": queue}
	return nil
}

func secretSet(v string, ok bool) bool { return ok && strings.TrimSpace(v) != "" }

// localMidnight is the start of today in the brand's timezone as a UTC timestamp.
func localMidnight(tz string) string {
	loc, err := time.LoadLocation(strings.TrimSpace(tz))
	if err != nil || tz == "" {
		loc = time.UTC
	}
	now := time.Now().In(loc)
	return db.FormatTime(time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc))
}

// ---------- scout ----------

type studioShot struct {
	TextHint   *db.ShotTextHint `json:"text_hint,omitempty"`
	OCRStatus  string           `json:"ocr_status"`
	ID         string           `json:"id"`
	TopicID    string           `json:"topic_id"`
	DurationMs int64            `json:"duration_ms"`
	IsClean    *bool            `json:"is_clean"`
	Status     string           `json:"status"`
	Manual     bool             `json:"manual"`
	PinHook    bool             `json:"pin_hook"`
	VisualTags []string         `json:"visual_tags,omitempty"`
	UsageCount int              `json:"usage_count"`
	Source     string           `json:"source"`
	Thumb      string           `json:"thumb"`
	Distance   int              `json:"hash_distance"` // to the closest earlier shot, -1 without hashes
	Twin       string           `json:"twin_id,omitempty"`
	CreatedAt  string           `json:"created_at"`
}

type studioTopic struct {
	ID       string `json:"id"`
	Query    string `json:"query"`
	Clean    int    `json:"clean"`
	Rejected int    `json:"rejected"`
	Untagged int    `json:"untagged"`
}

func (s *Server) studioScout(ctx context.Context, sc studioScope, topicID string, out *studioNode) error {
	st, err := s.opts.Store.GetStudioBrand(ctx, sc.Brand.ID)
	if err != nil {
		return err
	}
	cfg, _ := s.loadConfig()
	out.Settings = map[string]any{"shot_min_ms": st.ShotMinMs, "shot_max_ms": st.ShotMaxMs, "hash_distance": st.HashDistance,
		"stock_search": st.StockSearch, "min_scene_sec": st.MinSceneSec, "filter_black": st.FilterBlack, "vision_frames": st.VisionFrames}
	out.Caps = map[string]any{"ppocr": toolchain.CheckPPOCR(s.opts.Root) == nil, "stocks": secretSet(cfg.LookupSecret("PEXELS_API_KEY")) || secretSet(cfg.LookupSecret("PIXABAY_API_KEY")),
		"limits": map[string][2]int{"shot_min_ms": {1000, 4000}, "shot_max_ms": {2000, 8000}, "hash_distance": {0, 16}}}
	topics, err := s.opts.Store.ListTopics(ctx)
	if err != nil {
		return err
	}
	mine := []studioTopic{}
	for _, t := range topics {
		if t.BrandID == sc.Brand.ID {
			mine = append(mine, studioTopic{t.ID, t.Query, t.ShotsClean, t.ShotsRejected, t.ShotsUntagged})
		}
	}
	// Without a choice the studio opens the topic with the most footage.
	if !slices.ContainsFunc(mine, func(t studioTopic) bool { return t.ID == topicID }) {
		most := -1
		topicID = ""
		for _, t := range mine {
			if n := t.Clean + t.Rejected + t.Untagged; n > most {
				topicID, most = t.ID, n
			}
		}
	}
	shots := []studioShot{}
	if topicID != "" {
		if shots, err = s.studioShots(ctx, topicID); err != nil {
			return err
		}
	}
	for i := range shots {
		shots[i].Status = shotVerdict(shots[i], st)
	}
	out.Input = map[string]any{"topics": mine, "topic_id": topicID}
	out.Output = map[string]any{"shots": shots}
	return nil
}

// studioShots lists the newest shots of a topic with their distance to everything seen before.
func (s *Server) studioShots(ctx context.Context, topicID string) ([]studioShot, error) {
	list, err := s.opts.Store.ListTopicShots(ctx, topicID)
	if err != nil {
		return nil, err
	}
	index, err := s.opts.Store.ShotHashIndex(ctx)
	if err != nil {
		return nil, err
	}
	pins, err := s.opts.Store.ShotPinMap(ctx, topicID)
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(list, func(a, b db.TopicShot) int { return -cmpString(a.CreatedAt, b.CreatedAt) })
	if len(list) > 160 {
		list = list[:160]
	}
	out := make([]studioShot, len(list))
	for i, sh := range list {
		ocrStatus := "unscanned"
		if sh.TextHint != nil {
			if sh.TextHint.Hits > 0 {
				ocrStatus = "text_detected"
			} else {
				ocrStatus = "clean"
			}
		}
		row := studioShot{TextHint: sh.TextHint, OCRStatus: ocrStatus, ID: sh.ID, TopicID: sh.TopicID, DurationMs: sh.DurationMs, IsClean: sh.IsClean, Manual: sh.Manual,
			PinHook: pins[sh.ID], VisualTags: sh.VisualTags,
			UsageCount: sh.UsageCount, Source: shotSource(sh.SourceURL), Distance: -1, CreatedAt: sh.CreatedAt}
		if s.available(sh.ThumbPath) {
			row.Thumb = "/media/shot/" + sh.ID + "/thumb"
		}
		for _, other := range index {
			if other.ID == sh.ID {
				break // the index is ordered: only earlier shots count
			}
			for _, pair := range [][2]string{{sh.DHash, other.DHash}, {sh.PHash, other.PHash}} {
				if d, ok := db.HammingDistanceHex(pair[0], pair[1]); ok && (row.Distance < 0 || d < row.Distance) {
					row.Distance, row.Twin = d, other.ID
				}
			}
		}
		out[i] = row
	}
	return out, nil
}

func shotSource(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "local"
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	for _, known := range [][2]string{{"pexels", "pexels"}, {"pixabay", "pixabay"}, {"youtu", "youtube"}, {"tiktok", "tiktok"}} {
		if strings.Contains(host, known[0]) {
			return known[1]
		}
	}
	return host
}

// ---------- script ----------

type storyView struct {
	Revision     string       `json:"revision,omitempty"`
	Held         bool         `json:"storyboard_hold,omitempty"`
	VariantID    string       `json:"variant_id"`
	Status       string       `json:"status"`
	Angle        string       `json:"angle"`
	Hook         string       `json:"hook"`
	HookDuration int64        `json:"hook_duration_ms,omitempty"`
	Caption      string       `json:"caption"`
	Hashtags     []string     `json:"hashtags"`
	Scenes       []storyScene `json:"scenes"`
	Words        int          `json:"words"`
	Model        string       `json:"model"`
	Preset       string       `json:"preset"`
	CTAApplied   bool         `json:"cta_applied"`
	Offer        string       `json:"offer_url,omitempty"`
}

type storyScene struct {
	Text  string `json:"text"`
	Mood  string `json:"mood"`
	Words int    `json:"words"`
	Shot  string `json:"shot_id"`
	Thumb string `json:"thumb,omitempty"`
}

type presetView struct {
	ID       string     `json:"id"`
	Target   int        `json:"target_sec"`
	Words    [2]int     `json:"words"`
	Scenes   [2]int     `json:"scenes"`
	VideoSec [2]float64 `json:"video_sec"`
	// Accepted from the LLM: wider than the requested budget above.
	AcceptWords  [2]int `json:"accept_words"`
	AcceptScenes [2]int `json:"accept_scenes"`
	MinShots     int    `json:"min_shots"`
}

func (s *Server) studioScript(ctx context.Context, sc studioScope, out *studioNode) error {
	st, err := s.opts.Store.GetStudioBrand(ctx, sc.Brand.ID)
	if err != nil {
		return err
	}
	policy, err := s.opts.Store.PolicyFor(ctx, sc.Brand.ID, "")
	if err != nil && sc.Brand.ID != "" {
		return err
	}
	out.Settings = map[string]any{"target_duration_preset": policy.Preset, "cta_rotation_mode": policy.CTA,
		"auto_approve_policy": policy.Approve, "script_engine": st.ScriptEngine,
		"tone_preset": st.TonePreset, "custom_instruction": st.CustomInstruction, "angle_strictness": st.AngleStrictness}
	cfg, _ := s.loadConfig()
	local, _ := cfg.LocalLLM()
	primary := cfg.PrimaryLLM()
	cloudModel := primary.Model
	if primary.IsLocal() {
		local, cloudModel = primary, ""
	}
	out.Caps = map[string]any{"local": local.BaseURL != "" && local.Model != "", "local_model": local.Model,
		"cloud": cloudModel != "" && strings.TrimSpace(primary.APIKey) != "", "cloud_model": cloudModel,
		"primary_model": primary.Model, "provider": primary.Provider, "routing": cfg.LLMRoutingMode}
	presets := []presetView{}
	for _, id := range []string{monetize.Short40, monetize.Rewards70} {
		p := monetize.PresetFor(id)
		presets = append(presets, presetView{p.ID, p.TargetSec, [2]int{p.MinWords, p.MaxWords}, [2]int{p.MinScenes, p.MaxScenes},
			[2]float64{p.MinVideoSec, p.MaxVideoSec}, [2]int{p.AcceptMinWords, p.AcceptMaxWords}, [2]int{p.AcceptMinScenes, p.AcceptMaxScenes}, p.MinShots})
	}
	out.Input = map[string]any{"presets": presets, "cta": map[string]any{"text": sc.Brand.CTAText != "", "offer": sc.Brand.OfferURL != "", "slot": policy.Slot}}
	route, err := s.opts.Store.GeoRouteFor(ctx, sc.Brand.ID, "", "", time.Now())
	if errors.Is(err, db.ErrGeoPaused) {
		out.Input["geo_paused"] = true
	} else if err != nil {
		return err
	} else if route.Preset != "" {
		out.Input["geo_preset"] = route.Preset
		out.Input["geo_platform"] = route.Platform
	}
	out.Output = map[string]any{"story": nil}
	stories, err := s.brandVariants(ctx, sc.Brand.ID, func(v db.VariantView) bool { return strings.Contains(v.ScriptJSON, `"hook_text"`) }, 1)
	if err != nil {
		return err
	}
	if len(stories) > 0 {
		out.Output["story"] = s.parseStory(ctx, stories[0])
	}
	if usage, uErr := s.opts.Store.LatestScriptUsage(ctx, sc.Brand.ID); uErr == nil && usage != nil {
		out.Output["usage"] = usage
	}
	return nil
}

func (s *Server) parseStory(ctx context.Context, v db.VariantView) storyView {
	var raw struct {
		Model    string   `json:"script_model"`
		Angle    string   `json:"angle_title"`
		Hook     string   `json:"hook_text"`
		Caption  string   `json:"caption_text"`
		Hashtags []string `json:"hashtags"`
		ShotIDs  []string `json:"shot_ids"`
		Scenes   []struct {
			Narration string `json:"narration"`
			Mood      string `json:"mood"`
		} `json:"scenes"`
	}
	_ = json.Unmarshal([]byte(v.ScriptJSON), &raw)
	out := storyView{Revision: pipeline.StoryRevision(v), Held: v.StoryboardHold, VariantID: v.ID, Status: v.Status, Angle: raw.Angle, Hook: raw.Hook, Caption: raw.Caption, Hashtags: raw.Hashtags,
		Model: raw.Model, Preset: v.DurationPreset, CTAApplied: v.CTAApplied, Offer: v.OfferURL, Scenes: []storyScene{}}
	if raw.Hook != "" && deref(v.VideoPath) != "" {
		out.HookDuration = s.hookDuration(deref(v.VideoPath))
	}
	for i, sc := range raw.Scenes {
		row := storyScene{Text: sc.Narration, Mood: sc.Mood, Words: len(strings.Fields(sc.Narration))}
		if i < len(raw.ShotIDs) && raw.ShotIDs[i] != "" {
			row.Shot = raw.ShotIDs[i]
			row.Thumb = s.studioThumb(ctx, row.Shot)
		}
		out.Words += row.Words
		out.Scenes = append(out.Scenes, row)
	}
	return out
}
