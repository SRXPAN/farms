package server

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"farms/internal/audioassets"
	"farms/internal/db"
	"farms/internal/feeds"
	"farms/internal/monetize"
	"farms/internal/orchestrator"
	"farms/internal/pipeline"
	"farms/internal/toolchain"
)

// qcLabels name the QC checks in the operator's words.
var qcLabels = map[string]string{"file": "Файл", "resolution": "Кадр", "duration": "Тривалість", "audio": "Звук", "opening": "Старт",
	"freeze": "Фриз", "picture": "Чорне", "sync": "Синхрон", "tail": "Фінал", "subtitles": "Субтитри"}

// studioCheck is one line of a node test.
type studioCheck struct {
	Label  string `json:"label"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

type studioTest struct {
	OK     bool          `json:"ok"`
	Checks []studioCheck `json:"checks"`
	Data   any           `json:"data,omitempty"`
}

func (t *studioTest) add(label string, ok bool, detail string) {
	t.Checks = append(t.Checks, studioCheck{label, ok, detail})
}

// handleStudioTest runs one node on its current (possibly unsaved) settings without starting the
// farm: no state transition, no publication, no pass lock. Only the voice test and the feed test
// reach the network, the way their nodes do.
func (s *Server) handleStudioTest(w http.ResponseWriter, r *http.Request) {
	var req studioSave
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	sc, err := s.studioScope(r.Context(), req.Type, req.ID, req.BrandID)
	if err == nil && sc.Brand.ID == "" && sc.Type != "phone" {
		err = errors.New("спершу додайте бренд")
	}
	if err != nil {
		writeErr(w, studioStatus(err), err)
		return
	}
	var fields map[string]json.RawMessage
	if len(req.Settings) > 0 && json.Unmarshal(req.Settings, &fields) != nil {
		writeErr(w, http.StatusBadRequest, errors.New("settings має бути JSON-об’єктом"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	if fields == nil {
		fields = map[string]json.RawMessage{}
	}
	if req.Topic != "" {
		fields["topic_id"], _ = json.Marshal(req.Topic)
	}
	out := studioTest{Checks: []studioCheck{}}
	if err := s.runStudioTest(ctx, sc, fields, &out); err != nil {
		writeErr(w, studioStatus(err), err)
		return
	}
	out.OK = !slices.ContainsFunc(out.Checks, func(c studioCheck) bool { return !c.OK })
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) runStudioTest(ctx context.Context, sc studioScope, fields map[string]json.RawMessage, out *studioTest) error {
	st, err := s.opts.Store.GetStudioBrand(ctx, sc.Brand.ID)
	if err != nil {
		return err
	}
	if sub, ok := pick(fields, studioKeys[sc.Type]); ok {
		if err := json.Unmarshal(sub, &st); err != nil {
			return errors.New("некоректні значення налаштувань")
		}
		if err := st.Validate(); err != nil {
			return err
		}
	}
	switch sc.Type {
	case "sources":
		return s.testFeeds(ctx, sc, fields, out)
	case "scout":
		return s.testScout(ctx, sc, st, fields, out)
	case "script":
		return s.testScript(ctx, sc, fields, out)
	case "voice":
		var trim struct {
			VADTrim *bool `json:"vad_trim"`
		}
		sub, _ := pick(fields, []string{"vad_trim"})
		_ = json.Unmarshal(sub, &trim)
		media, _ := s.opts.Store.GetBrandMediaSettings(ctx, sc.Brand.ID)
		if trim.VADTrim != nil {
			media.VADTrim = *trim.VADTrim
		}
		preview, err := s.speakSample(ctx, ttsPreviewRequest{BrandID: sc.Brand.ID, TTSEngine: st.TTSEngine, VoiceRatePct: st.VoiceRatePct, VADPauseMs: st.VADPauseMs, VADTrim: media.VADTrim})
		if err != nil {
			out.add("Озвучка", false, err.Error())
			return nil
		}
		out.add("Озвучка", true, fmt.Sprintf("%s · %.1f с", preview.Engine, float64(preview.DurationMs)/1000))
		out.add("Паузи", true, fmt.Sprintf("вирізано %d · %d мс", len(preview.VADCuts), preview.TrimmedMs))
		out.Data = preview
	case "render":
		s.testRender(st, fields, out)
	case "qc":
		return s.testQC(ctx, sc, fields, out)
	case "channel":
		return s.testChannel(ctx, sc, fields, out)
	case "phone":
		return s.testPhone(ctx, sc, fields, out)
	}
	return nil
}

func (s *Server) testFeeds(ctx context.Context, sc studioScope, fields map[string]json.RawMessage, out *studioTest) error {
	var draft map[string]db.FeedPatch
	if raw, ok := fields["feeds"]; ok && json.Unmarshal(raw, &draft) != nil {
		return errors.New("некоректні перемикачі стрічок")
	}
	all, err := s.opts.Store.ListBrandFeeds(ctx)
	if err != nil {
		return err
	}
	samples := map[string][]string{}
	poller := &feeds.Poller{}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	for _, f := range all {
		enabled := f.Status == "ACTIVE"
		if sw := draft[f.ID]; sw.Active != nil {
			enabled = *sw.Active
		}
		if f.BrandID != sc.Brand.ID || !enabled || len(out.Checks) >= 5 {
			continue
		}
		items, err := poller.Fetch(ctx, f)
		if err != nil {
			out.add(f.Provider, false, err.Error())
			continue
		}
		titles := []string{}
		for _, it := range items[:min(3, len(items))] {
			titles = append(titles, it.Title)
		}
		samples[f.ID] = titles
		out.add(f.Provider, len(items) > 0, fmt.Sprintf("%d записів", len(items)))
	}
	if len(out.Checks) == 0 {
		out.add("Стрічки", false, "немає активних стрічок")
	}
	out.Data = samples
	return nil
}

func (s *Server) testScript(ctx context.Context, sc studioScope, fields map[string]json.RawMessage, out *studioTest) error {
	policy, err := s.opts.Store.PolicyFor(ctx, sc.Brand.ID, "")
	if err != nil {
		return err
	}
	p := policy.Policy
	if sub, ok := pick(fields, policyKeys["script"]); ok {
		if json.Unmarshal(sub, &p) != nil || p.Validate(false) != nil {
			return errors.New("некоректні правила сценарію")
		}
	}
	preset := monetize.PresetFor(p.Preset)
	stories, err := s.brandVariants(ctx, sc.Brand.ID, func(v db.VariantView) bool { return strings.Contains(v.ScriptJSON, `"hook_text"`) }, 1)
	if err != nil {
		return err
	}
	topics, _ := s.opts.Store.ListTopics(ctx)
	clean := 0
	for _, t := range topics {
		if t.BrandID == sc.Brand.ID {
			clean = max(clean, t.ShotsClean)
		}
	}
	out.add("Чисті плани", clean >= preset.MinShots, fmt.Sprintf("%d з %d", clean, preset.MinShots))
	out.add("CTA", p.CTA == monetize.CTAOff || sc.Brand.CTAText != "" || sc.Brand.OfferURL != "", map[bool]string{true: "є текст або офер", false: "без офера"}[sc.Brand.CTAText != "" || sc.Brand.OfferURL != ""])
	if len(stories) == 0 {
		out.add("Сценарій", false, "ще немає")
		return nil
	}
	story := s.parseStory(ctx, stories[0])
	out.add("Слова", story.Words >= preset.AcceptMinWords && story.Words <= preset.AcceptMaxWords, fmt.Sprintf("%d, норма %d–%d", story.Words, preset.MinWords, preset.MaxWords))
	out.add("Сцени", len(story.Scenes) >= preset.AcceptMinScenes && len(story.Scenes) <= preset.AcceptMaxScenes, fmt.Sprintf("%d, норма %d–%d", len(story.Scenes), preset.MinScenes, preset.MaxScenes))
	out.add("Хук", strings.TrimSpace(story.Hook) != "", story.Hook)
	out.Data = story
	return nil
}

func (s *Server) testRender(st db.StudioBrand, fields map[string]json.RawMessage, out *studioTest) {
	enabled := func(name string) bool { return string(fields[name]) != "false" }
	layout := toolchain.Resolve(s.opts.Root)
	_, _, err := layout.LookPath("ffmpeg")
	out.add("FFmpeg", err == nil, map[bool]string{true: "знайдено", false: "не знайдено"}[err == nil])
	fonts, _ := filepath.Glob(filepath.Join(s.opts.Root, "data", "assets", "fonts", "*.[ot]tf"))
	out.add("Шрифти", len(fonts) > 0, fmt.Sprint(len(fonts)))
	inv := audioassets.Count(s.opts.Root)
	if enabled("music") && st.MusicVolumePct > 0 {
		out.add("Музика", inv.Problem == "" && inv.Music > 0, fmt.Sprintf("%d дозволено · %d%%", inv.Music, st.MusicVolumePct))
	}
	if enabled("memes") {
		out.add("Меми", inv.Memes > 0, fmt.Sprint(inv.Memes))
	}
	if enabled("overlays") {
		out.add("Накладки", inv.Overlays > 0, fmt.Sprint(inv.Overlays))
	}
	if _, err := os.Stat(filepath.Join(s.opts.Root, "adapters", "renderer", "ffmpeg_stable_ts", ".venv")); err != nil {
		out.add("Рендерер", false, "немає середовища адаптера")
	}
	out.Data = inv
}

func (s *Server) testQC(ctx context.Context, sc studioScope, fields map[string]json.RawMessage, out *studioTest) error {
	var want struct {
		Variant string `json:"variant_id"`
	}
	if raw, ok := fields["variant_id"]; ok {
		_ = json.Unmarshal(raw, &want.Variant)
	}
	list, err := s.brandVariants(ctx, sc.Brand.ID, func(v db.VariantView) bool {
		return (want.Variant == "" || v.ID == want.Variant) && s.available(deref(v.VideoPath))
	}, 1)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		out.add("Відео", false, "немає готового відео")
		return nil
	}
	cfg, _ := s.loadConfig()
	rep, err := pipeline.InspectAgain(ctx, s.opts.Root, cfg, s.opts.Store, list[0].Variant)
	if err != nil {
		out.add("FFmpeg", false, err.Error())
		return nil
	}
	for _, c := range rep.Checks {
		label := qcLabels[c.Name]
		if label == "" {
			label = c.Name
		}
		out.add(label, c.OK, c.Detail)
	}
	out.Data = map[string]any{"variant_id": list[0].ID, "report": rep}
	return nil
}

// testChannel plans the next slots of the account with the settings on screen, without saving.
func (s *Server) testChannel(ctx context.Context, sc studioScope, fields map[string]json.RawMessage, out *studioTest) error {
	accounts, err := s.opts.Store.ListAccounts(ctx, "")
	if err != nil {
		return err
	}
	i := slices.IndexFunc(accounts, func(a db.PlatformAccount) bool { return a.ID == sc.ID })
	if i < 0 {
		return errNotFound("канал не знайдено")
	}
	a := accounts[i]
	limits := db.AccountLimits{MaxPostsPerDay: a.MaxPostsPerDay, WindowStart: a.PostingWindowStart, WindowEnd: a.PostingWindowEnd, CTAMode: a.CTAMode}
	sub, _ := pick(fields, []string{"max_posts_per_day", "posting_window_start", "posting_window_end"})
	_ = json.Unmarshal(sub, &limits)
	mask, _ := s.opts.Store.GetPostingHours(ctx, a.ID)
	if raw, ok := fields["week_mask"]; ok {
		if json.Unmarshal(raw, &mask) != nil || mask != "" && !db.ValidWeekMask(mask) {
			out.add("Сітка", false, "оберіть хоча б одну годину")
			return nil
		}
	}
	if raw, ok := fields["warmup_days"]; ok {
		_ = json.Unmarshal(raw, &a.WarmupDays)
	}
	now := time.Now()
	wp := orchestrator.EffectiveWarmup(a.AccountStatus, a.WarmupStartedAt, a.WarmupDays, max(1, limits.MaxPostsPerDay), now)
	status := map[string]string{"ACTIVE": "Активний", "WARMING_UP": "Прогрів", "COOLDOWN": "Пауза захисту", "NEW": "Новий",
		"NEEDS_HUMAN": "Потрібна дія", "BANNED": "Заблоковано"}[a.AccountStatus]
	out.add("Статус", wp.Allowed, cmp.Or(status, a.AccountStatus))
	if !wp.Allowed {
		return nil
	}
	counts, _ := s.opts.Store.AccountScheduledCountsByLocalDate(ctx, a.ID, sc.Brand.TargetTimezone)
	if counts == nil {
		counts = map[string]int{}
	}
	loc, err := time.LoadLocation(sc.Brand.TargetTimezone)
	if err != nil {
		loc = time.UTC
	}
	slots := []string{}
	for len(slots) < 6 {
		at, err := orchestrator.ComputeScheduleSlot(orchestrator.ScheduleInput{Now: now, TargetTimezone: loc.String(), WindowStart: limits.WindowStart,
			WindowEnd: limits.WindowEnd, MaxPostsPerDay: wp.MaxPerDay, MinGapDays: wp.MinGapDays, ExistingDayCounts: counts, WeekHours: mask,
			JitterMin: 0, JitterMax: 0}, func(int, int) int { return 0 })
		if err != nil {
			out.add("Розклад", false, err.Error())
			break
		}
		slots = append(slots, db.FormatTime(at))
		counts[at.In(loc).Format("2006-01-02")]++
	}
	if len(slots) > 0 {
		out.add("Слоти", true, fmt.Sprintf("%d · %d/день", len(slots), wp.MaxPerDay))
	}
	out.Data = map[string]any{"slots": slots, "per_day": wp.MaxPerDay, "gap_days": wp.MinGapDays}
	return nil
}
