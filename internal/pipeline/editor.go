package pipeline

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/monetize"
	"farms/internal/research"
	"farms/internal/sanity"
)

type SceneEdit struct {
	ShotID    string `json:"shot_id"`
	Narration string `json:"narration"`
	// Stance and Facts are sent only for a script of the new route. Empty keeps what was there.
	Stance string   `json:"stance,omitempty"`
	Facts  []string `json:"facts,omitempty"`
}

type StoryEdit struct {
	Revision string      `json:"revision"`
	Hook     string      `json:"hook_text"`
	Caption  string      `json:"caption_text"`
	Scenes   []SceneEdit `json:"scenes"`
}

type Choice struct {
	ID       string   `json:"id"`
	Tags     []string `json:"tags"`
	Duration int64    `json:"duration_ms"`
}

type StoryEditor struct {
	Edit    StoryEdit `json:"edit"`
	Angle   string    `json:"angle"`
	Choices []Choice  `json:"choices"`
	Words   [2]int    `json:"words"` // the spoken length the gate accepts
	before  db.Variant
	story   topicStoryboard
	preset  monetize.Preset
	policy  videoPlan
	fiction bool
	text    *db.ScriptText // nil for the old route
	facts   *research.Report
	given   []string
	cast    *casting // nil when the scenes were not matched one by one
	store   *db.Store
}

// StoryRevision is empty once a render or a publication owns the variant.
func StoryRevision(v db.VariantView) string {
	if v.RecipeID != db.TopicRecipeID || v.PubID != "" || (v.Status != "MUTATED" && v.Status != "REVIEW_BUFFER" && v.Status != "READY") {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(v.ID+v.UpdatedAt+v.Status+v.ScriptJSON)))
}

func OpenStory(ctx context.Context, s *db.Store, id string) (StoryEditor, error) {
	e := StoryEditor{store: s}
	v, err := s.GetVariantView(ctx, id)
	if err != nil {
		return e, err
	}
	e.Edit.Revision = StoryRevision(v)
	if e.Edit.Revision == "" {
		return e, errors.New("редагування доступне до планування публікації")
	}
	b := &e.story
	if json.Unmarshal([]byte(v.ScriptJSON), b) != nil || len(b.Scenes) == 0 || len(b.Scenes) != len(b.ShotIDs) && !b.textOnly() ||
		!models.IsValidSafeID(b.TopicID) || db.TopicSourceID(b.TopicID) != v.SourceID {
		return e, errors.New("некоректна кадрівка")
	}
	shots, err := s.EditorialShots(ctx, b.TopicID, v.ID)
	if err != nil {
		return e, err
	}
	brand, err := s.GetBrandByID(ctx, v.BrandID)
	if err != nil {
		return e, err
	}
	accounts, err := s.ListAccounts(ctx, v.BrandID)
	if err != nil {
		return e, err
	}
	facts, _, err := videoEvidence(ctx, s, id)
	if err != nil {
		return e, err
	}
	e.fiction, e.facts = facts != nil && facts.Kind == "fiction", facts
	if e.text, err = s.ScriptText(ctx, id); err != nil {
		return e, err
	}
	topic, err := s.GetTopic(ctx, b.TopicID)
	if err != nil {
		return e, err
	}
	e.given = []string{topic.Query, topic.AngleBrief, ReadReview(e.text).Brief}
	e.policy.mode, e.policy.text = resolveBrandCTA(brand, accounts)
	e.policy.cta.Applied = v.CTAApplied
	e.before, e.preset = v.Variant, b.budget(v.DurationPreset)
	e.Words = [2]int{e.preset.AcceptMinWords, e.preset.AcceptMaxWords}
	e.Angle = b.AngleTitle
	e.Edit.Hook = b.HookText
	e.Edit.Caption = b.CaptionText
	for i, scene := range b.Scenes {
		edit := SceneEdit{Narration: scene.Narration, Stance: scene.Stance, Facts: scene.Facts}
		if !b.textOnly() {
			edit.ShotID = b.ShotIDs[i]
		}
		e.Edit.Scenes = append(e.Edit.Scenes, edit)
	}
	if b.directed() {
		if e.cast, err = newCasting(ctx, &Engine{Store: s}, v.ID, v.BrandID, b); err != nil {
			return e, err
		}
	}
	e.Choices = []Choice{}
	for _, sh := range shots {
		e.Choices = append(e.Choices, Choice{sh.ID, sh.VisualTags, sh.DurationMs})
	}
	return e, nil
}

type RenderPlan struct {
	before  db.Variant
	topic   string
	ids     []string
	raw     string
	summary string
	text    *db.ScriptText
	blocked error // why nobody may approve this text
}

// textOnly is a script that has no footage yet.
func (s topicStoryboard) textOnly() bool { return s.Genre != "" && len(s.ShotIDs) == 0 }

func (e StoryEditor) Prepare(root string, edit StoryEdit) (RenderPlan, error) {
	var plan RenderPlan
	if edit.Revision != e.Edit.Revision {
		return plan, errors.New("кадрівка змінилася, відкрийте редактор знову")
	}
	valid := func(v string, n int) bool {
		return strings.TrimSpace(v) != "" && utf8.RuneCountInString(v) <= n && !strings.ContainsRune(v, 0)
	}
	if len(edit.Scenes) != len(e.story.Scenes) || !valid(edit.Hook, 300) || !valid(edit.Caption, 2200) {
		return plan, errors.New("перевірте кількість сцен, хук і підпис")
	}
	positions := map[string]int{}
	for i, sh := range e.Choices {
		positions[sh.ID] = i + 1
	}
	b := e.story
	b.Scenes = append([]storyScene(nil), b.Scenes...)
	bare := b.textOnly()
	if !bare {
		b.ShotIDs = make([]string, len(b.Scenes))
	}
	b.HookText, b.CaptionText = edit.Hook, edit.Caption
	for i, sc := range edit.Scenes {
		drawn := !b.Scenes[i].Show.NeedsShot() && sc.ShotID == ""
		if !bare && !drawn && positions[sc.ShotID] == 0 || !valid(sc.Narration, 1500) {
			return plan, fmt.Errorf("сцена %d: потрібні текст і прийнятий план цієї теми", i+1)
		}
		if !bare {
			b.ShotIDs[i], b.Scenes[i].Shot = sc.ShotID, positions[sc.ShotID]
		}
		b.Scenes[i].Narration = strings.TrimSpace(sc.Narration)
		if b.Genre != "" {
			b.Scenes[i].source(sc, e.facts)
		}
	}
	if err := b.restage(e.story, e.stageSet(root)); err != nil {
		return plan, err
	}
	if e.cast != nil && !bare {
		c := *e.cast
		c.sb = &b
		if err := c.syncPicks(e.story); err != nil {
			return plan, err
		}
	}
	gate, err := sanity.LoadDir(filepath.Join(root, "config"))
	if err != nil {
		return plan, errors.New("не вдалося завантажити Sanity Gate")
	}
	eng := Engine{Sanity: gate}
	if bare {
		b, err = eng.validateText(b, e.before.Language, e.preset)
	} else {
		b, err = eng.validateStoryboard(b, len(positions), e.before.Language, e.preset, nil)
	}
	if err != nil {
		return plan, err
	}
	if err = e.policy.check(append(b.narration(), b.HookText, b.CaptionText)...); err != nil {
		return plan, err
	}
	if e.fiction {
		if err = marked(b); err != nil {
			return plan, err
		}
	}
	if b.HookText != e.story.HookText {
		b.HookSummary = strings.Join(strings.Fields(b.HookText), " ")
	}
	b.timing()
	text, blocked, err := e.reviewed(root, b)
	if err != nil {
		return plan, err
	}
	raw, err := json.Marshal(b)
	return RenderPlan{e.before, b.TopicID, b.ShotIDs, string(raw), b.HookSummary, text, blocked}, err
}

// SaveDraft reserves only clean shots and holds the edited script until explicitly rendered.
func (p RenderPlan) SaveDraft(ctx context.Context, s *db.Store, now time.Time) error {
	return s.SaveStoryboard(ctx, p.before, p.topic, p.ids, p.raw, p.summary, true, p.text, now)
}

func (p RenderPlan) Render(ctx context.Context, o PassOptions) (RunSummary, error) {
	var sum RunSummary
	err := withLockedEngine(ctx, o, func(e *Engine, boot string) error {
		var err error
		sum, err = e.renderEdit(ctx, boot, p)
		return err
	})
	return sum, err
}

// No generation, scheduling or export. Reuse the normal TTS, multi_scene and validator stages.
func (e Engine) renderEdit(ctx context.Context, boot string, p RenderPlan) (RunSummary, error) {
	var sum RunSummary
	var sb topicStoryboard
	if err := json.Unmarshal([]byte(p.raw), &sb); err != nil {
		return sum, err
	}
	if p.blocked != nil {
		return sum, p.blocked
	}
	// The draft stays a draft while its facts are not confirmed.
	if err := e.checkEvidence(ctx, p.before.ID, sb); err != nil {
		return sum, err
	}
	if sb.textOnly() {
		return e.approveText(ctx, boot, p)
	}
	if sb.directed() { // the author has seen the shots together with the text
		sb.confirmPicks()
		raw, err := json.Marshal(sb)
		if err != nil {
			return sum, err
		}
		p.raw = string(raw)
	}
	if err := e.Store.SaveStoryboard(ctx, p.before, p.topic, p.ids, p.raw, p.summary, false, confirmed(p.text), e.now()); err != nil {
		return sum, errors.New("дані змінилися, оновіть кадрівку")
	}
	return e.renderOne(ctx, boot, p.before.ID)
}

// renderOne takes one saved script to the quality check. A value receiver keeps the scope inside.
func (e Engine) renderOne(ctx context.Context, boot, id string) (RunSummary, error) {
	var sum RunSummary
	e.scope = map[string]bool{id: true}
	if err := e.processMutatedVariants(ctx, boot, &sum); err != nil {
		return sum, err
	}
	if err := e.processRenderedVariants(ctx, boot); err != nil {
		return sum, err
	}
	v, err := e.Store.GetVariantView(ctx, id)
	if err == nil && v.Status == "MUTATED" && v.StoryboardHold && v.ErrorReason != "" {
		return sum, footageGap{v.ErrorReason}
	}
	if err == nil && v.Status != "REVIEW_BUFFER" && v.Status != "READY" && v.ErrorReason != "" {
		return sum, errors.New(v.ErrorReason) // the person reads why, not where to look for it
	}
	if err != nil || (v.Status != "REVIEW_BUFFER" && v.Status != "READY") {
		return sum, errors.New("рендер не завершено, перевірте варіант у Pipeline")
	}
	return sum, nil
}
