package server

import (
	"context"
	"encoding/json"
	"errors"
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
	queue, err := s.opts.Store.ListImports(ctx)
	if err != nil {
		return err
	}
	own, err := s.sourceSettings(ctx, sc.Brand.ID, all, cfg.IngestMaxSourceMinutes)
	if err != nil {
		return err
	}
	out.Settings = map[string]any{"stock_search": st.StockSearch, "feeds": switches,
		"poll_every_min": own.PollEveryMin, "max_donor_min": own.MaxDonorMin, "auto_process_new": own.AutoProcessNew}
	out.Caps = map[string]any{
		"stocks": map[string]bool{
			"pexels":  secretSet(cfg.LookupSecret("PEXELS_API_KEY")),
			"pixabay": secretSet(cfg.LookupSecret("PIXABAY_API_KEY")),
			"bgutil":  secretSet(cfg.LookupSecret("YTDLP_POT_PROVIDER_URL")),
		},
	}
	out.Input = map[string]any{"feeds": feeds, "since": midnight}
	out.Output = map[string]any{"items": fresh, "sources": queue[:min(len(queue), maxStudioImports)], "summary": db.SummarizeSources(queue)}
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

type studioTopic struct {
	ID       string `json:"id"`
	Query    string `json:"query"`
	Clean    int    `json:"clean"`
	Rejected int    `json:"rejected"`
	Untagged int    `json:"untagged"`
	Text     int    `json:"text"`    // shots with any text on the picture
	Scanned  int    `json:"scanned"` // shots seen by PP-OCR
	MinClean int    `json:"min_clean"`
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
			mine = append(mine, studioTopic{t.ID, t.Query, t.ShotsClean, t.ShotsRejected, t.ShotsUntagged, t.ShotsText, t.ShotsScanned, t.MinCleanShots})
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

// ---------- script ----------

type storyView struct {
	Revision     string              `json:"revision,omitempty"`
	Held         bool                `json:"storyboard_hold,omitempty"`
	VariantID    string              `json:"variant_id"`
	Status       string              `json:"status"`
	Angle        string              `json:"angle"`
	Hook         string              `json:"hook"`
	HookDuration int64               `json:"hook_duration_ms,omitempty"`
	Caption      string              `json:"caption"`
	Hashtags     []string            `json:"hashtags"`
	Scenes       []storyScene        `json:"scenes"`
	Words        int                 `json:"words"`
	Model        string              `json:"model"`
	Preset       string              `json:"preset"`
	CTAApplied   bool                `json:"cta_applied"`
	Offer        string              `json:"offer_url,omitempty"`
	SourceType   string              `json:"source_type"` // topic | donor
	SourceTitle  string              `json:"source_title"`
	TopicID      string              `json:"topic_id,omitempty"`
	SourceID     string              `json:"source_id,omitempty"`
	Seconds      int                 `json:"est_sec"`
	Fragment     *storyFragment      `json:"fragment,omitempty"` // the speech a donor script is written for
	Text         *pipeline.StoryText `json:"text,omitempty"`     // the editorial side of a script written before its footage
	Budget       *presetView         `json:"budget,omitempty"`   // its own length, when it is not the one of the preset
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
	rules, err := s.opts.Store.GetEditorRules(ctx, sc.Brand.ID)
	if err != nil {
		return err
	}
	out.Settings = map[string]any{"target_duration_preset": policy.Preset, "cta_rotation_mode": policy.CTA, "use_feedback": rules.Feedback,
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
		presets = append(presets, presetViewOf(monetize.PresetFor(id)))
	}
	out.Input = map[string]any{"presets": presets, "genres": genreViews(), "cta": map[string]any{"text": sc.Brand.CTAText != "", "offer": sc.Brand.OfferURL != "", "slot": policy.Slot}}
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
	if err := s.scriptMaterials(ctx, sc.Brand, out); err != nil {
		return err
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
	out := storyView{Revision: pipeline.DraftRevision(v), Held: v.StoryboardHold, VariantID: v.ID, Status: v.Status, Angle: raw.Angle, Hook: raw.Hook, Caption: raw.Caption, Hashtags: raw.Hashtags,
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
	s.storyOrigin(ctx, v, &out)
	if text, err := pipeline.ReadStoryText(ctx, s.opts.Store, v); err == nil && text != nil {
		budget := presetViewOf(text.Budget)
		out.Text, out.Budget = text, &budget
		out.Seconds = (out.Words*budget.Target*2 + (budget.Words[0]+budget.Words[1])/2) / (budget.Words[0] + budget.Words[1])
	}
	return out
}
