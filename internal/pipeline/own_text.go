package pipeline

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"farms/internal/db"
	"farms/internal/editorial"
	"farms/internal/sanity"
	"farms/internal/staging"
)

// A video of an author's ready text. No model writes, reads or judges it, so it needs no key and costs nothing:
// the local voice reads the words, the clips of the author show them and the drawn host tells the rest.

// OwnText is one order. Without a variant it makes a new video, with one it changes the same video.
type OwnText struct {
	TopicID, VariantID   string
	Title, Caption, Text string
	Shots                []string // clips of the topic in the order of the author
}

func (o OwnText) key() string {
	sum := sha256.Sum256([]byte(strings.Join(append([]string{o.TopicID, o.Title, o.Caption, strings.Join(editorial.Sentences(o.Text), "\n")}, o.Shots...), "\x00")))
	return fmt.Sprintf("own:%x", sum[:16])
}

// SaveOwn turns the text into scenes and keeps it as a draft. The same order gives the same video.
func SaveOwn(ctx context.Context, o PassOptions, in OwnText) (string, error) {
	gate, err := sanity.LoadDir(filepath.Join(o.Root, "config"))
	if err != nil {
		return "", errors.New("не вдалося завантажити мовні правила, відновіть файли програми")
	}
	e := &Engine{Root: absRoot(o.Root), Config: o.Config, Store: o.Store, Sanity: gate, Logger: o.Logger}
	return e.saveOwn(ctx, in)
}

func (e *Engine) saveOwn(ctx context.Context, in OwnText) (string, error) {
	in.Title, in.Caption = strings.Join(strings.Fields(in.Title), " "), strings.TrimSpace(in.Caption)
	if in.Title == "" {
		return "", errors.New("дайте відео назву: її буде видно на початку")
	}
	if err := editorial.CheckOwn(in.Text); err != nil {
		return "", err
	}
	t, err := e.Store.GetTopic(ctx, in.TopicID)
	if err != nil {
		return "", err
	}
	brand, err := e.Store.GetBrandByID(ctx, t.BrandID)
	if err != nil {
		return "", err
	}
	old, err := e.ownVideo(ctx, in)
	if err != nil {
		return "", err
	}
	if text, err := e.Store.ScriptText(ctx, old); err != nil {
		return "", err
	} else if old != "" && text != nil && text.OrderKey == in.key() {
		return old, nil // nothing has changed: finished parts stay
	}
	sb, preset, err := e.ownStory(ctx, t, in)
	if err != nil {
		return "", err
	}
	plan, err := e.planOrder(ctx, brand, t, StoryOrder{Preset: preset, Hold: true})
	if err != nil {
		return "", err
	}
	sb.CaptionText = plan.caption(sb.CaptionText)
	if err := plan.check(append(sb.narration(), sb.HookText, sb.CaptionText)...); err != nil {
		return "", errors.New("приберіть посилання й рекламний заклик: у бренду немає пропозиції для глядачів")
	}
	if sb, err = e.validateText(sb, t.Language, sb.budget(preset)); err != nil {
		return "", err
	}
	raw, err := json.Marshal(sb)
	if err != nil {
		return "", err
	}
	review, err := json.Marshal(ScriptReview{Reason: "Текст написав автор", Problems: []editorial.Problem{}, Fixes: []scriptFix{}})
	if err != nil {
		return "", err
	}
	text := &db.ScriptText{OrderKey: in.key(), Review: string(review)}
	if old == "" {
		v, err := e.Store.CreateStoryboard(ctx, t, db.Storyboard{VoiceID: brand.VoiceID, Script: string(raw), Preset: preset, Hold: true, CTA: plan.cta,
			ShotIDs: sb.ShotIDs, Text: text}, e.now())
		return v.ID, err
	}
	if err := e.Store.ReopenOwn(ctx, old, e.now()); err != nil {
		return "", err
	}
	v, err := e.Store.GetVariantView(ctx, old)
	if err != nil {
		return "", err
	}
	if err := e.Store.SaveStoryboard(ctx, v.Variant, t.ID, sb.ShotIDs, string(raw), sb.HookSummary, true, text, e.now()); err != nil {
		return "", ErrScriptChanged
	}
	return old, e.Store.SetOwnPreset(ctx, old, preset)
}

// ownVideo finds the video this order changes. A published one is left alone.
func (e *Engine) ownVideo(ctx context.Context, in OwnText) (string, error) {
	if in.VariantID == "" {
		return e.Store.OwnStory(ctx, in.key())
	}
	v, err := e.Store.GetVariantView(ctx, in.VariantID)
	if err != nil {
		return "", nil // it was deleted meanwhile, so the order makes a new one
	}
	if !IsOwnText(v.ScriptJSON) || v.SourceID != db.TopicSourceID(in.TopicID) || v.PubID != "" {
		return e.Store.OwnStory(ctx, in.key())
	}
	return v.ID, nil
}

// ownLanguage refuses a text the voice of the channel would spell out letter by letter.
func ownLanguage(gate *sanity.Gate, text, lang string) error {
	if _, err := gate.SanitizeAndCheck(text, sanity.CheckOptions{Language: lang}); err != nil {
		return errors.New("текст має бути мовою бренду, інакше голос прочитає його неправильно")
	}
	return nil
}

// IsOwnText reports a script whose words belong to its author.
func IsOwnText(script string) bool {
	var sb struct {
		Genre string `json:"genre"`
	}
	return json.Unmarshal([]byte(script), &sb) == nil && sb.Genre == editorial.Own
}

// ownStory builds the scenes. Everything here is a rule, so the same input always gives the same video.
func (e *Engine) ownStory(ctx context.Context, t db.Topic, in OwnText) (topicStoryboard, string, error) {
	studio, err := e.Store.GetStudioBrand(ctx, t.BrandID)
	if err != nil {
		return topicStoryboard{}, "", err
	}
	lines, words := editorial.Sentences(in.Text), 0
	for _, s := range lines {
		words += len(spokenWords(s))
	}
	clips, err := e.ownClips(ctx, t, in.Shots)
	if err != nil {
		return topicStoryboard{}, "", err
	}
	perSec := editorial.WordsPerSecond(t.Language, studio.VoiceRatePct)
	parts := cutOwn(lines, clips, func(s string) float64 { return float64(len(spokenWords(s))) / perSec })
	length, preset, err := editorial.MeasureOwn(t.Language, studio.VoiceRatePct, words, len(parts))
	if err != nil {
		return topicStoryboard{}, "", err
	}
	_, who, hosted := e.hostOf(ctx, t.BrandID)
	hosted = hosted && drawable(who)
	caption := in.Caption
	if caption == "" {
		caption = in.Title + "\n" + lines[0]
	}
	sb := topicStoryboard{TopicID: t.ID, Genre: editorial.Own, Length: &length, AngleTitle: in.Title, HookSummary: in.Title, HookText: in.Title, CaptionText: caption, Hashtags: []string{}}
	drawn := 0
	for i, p := range parts {
		sc := storyScene{ID: fmt.Sprintf("s%d", i+1), Role: editorial.OwnRole, Narration: p.text, Stance: editorial.Fact, Sec: p.sec}
		if len(p.clips) == 0 {
			drawn++
			sc.Show = hostShow(i, len(parts))
			sc.Pick = sc.drawn()
		} else {
			sc.Show = &staging.Show{Type: staging.Shot, Emotion: staging.Neutral, By: staging.ByAuthor}
			sc.Pick = &scenePick{Shot: p.clips[0].ID, By: byAuthor, State: sceneOK, Reason: "ваш кліп", Confirmed: true}
			for _, c := range p.clips {
				sc.Pick.Have += float64(c.DurationMs) / 1000
			}
			for _, c := range p.clips[1:] {
				sc.Pick.Spare = append(sc.Pick.Spare, c.ID)
			}
		}
		sb.Scenes = append(sb.Scenes, sc)
	}
	if drawn > 0 && !hosted {
		return sb, "", errors.New("кліпів замало для всього тексту: додайте ще або ввімкніть ведучого в студії «Монтаж»")
	}
	sb.Style = staging.Mixed
	if drawn == len(parts) {
		sb.Style = staging.Hosted
	} else if drawn == 0 {
		sb.Style = staging.Shots
	}
	sb.takePicks()
	return sb, preset, nil
}

// hostShow lets the host greet, talk and say goodbye without a word from a model.
func hostShow(i, n int) *staging.Show {
	moods := []string{staging.Neutral, staging.Curious, staging.Delight}
	mood := moods[i%len(moods)]
	if i == 0 || i == n-1 {
		mood = staging.Delight
	}
	return &staging.Show{Type: staging.Host, Emotion: mood, By: staging.ByAuthor}
}

// ownClips reads the chosen clips and refuses at once what the montage would refuse later.
func (e *Engine) ownClips(ctx context.Context, t db.Topic, ids []string) ([]db.TopicShot, error) {
	sb := topicStoryboard{TopicID: t.ID, Genre: editorial.Own, Scenes: []storyScene{{}}}
	c, err := newCasting(ctx, e, "", t.BrandID, &sb)
	if err != nil {
		return nil, err
	}
	var out []db.TopicShot
	for _, id := range ids {
		j := c.index(id)
		if j < 0 {
			return nil, errors.New("один із кліпів видалений або заборонений, приберіть його зі списку")
		}
		if v := c.judge(0, j, true); v.State == "reject" {
			return nil, fmt.Errorf("кліп «%s» не можна взяти: %s", shotTitle(c.pool[j]), v.Reason)
		}
		if !slices.ContainsFunc(out, func(sh db.TopicShot) bool { return sh.ID == id }) {
			out = append(out, c.pool[j])
		}
	}
	return out, nil
}
