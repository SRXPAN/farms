package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"farms/internal/db"
	"farms/internal/editorial"
	"farms/internal/research"
)

func textRules(root, language string, g editorial.Genre, report *research.Report, given []string, sells bool) editorial.Rules {
	return editorial.Rules{Genre: g, Report: report, Given: given, Sells: sells, Cliches: wornPhrases(root, language)}
}

// source takes what the author said about a scene: how to understand it and which facts it states.
func (sc *storyScene) source(edit SceneEdit, report *research.Report) {
	if slices.Contains(editorial.Stances, edit.Stance) {
		sc.Stance = edit.Stance
	}
	if edit.Facts == nil || report == nil {
		return
	}
	sc.Facts = nil
	for _, f := range report.Usable() {
		if slices.Contains(edit.Facts, f.ID) {
			sc.Facts = append(sc.Facts, f.ID)
		}
	}
}

// reviewed repeats the free checks after a manual edit. The remarks of the critic stay only for the parts
// nobody touched, and the version before the edit is kept until the author approves a new one.
func (e StoryEditor) reviewed(root string, b topicStoryboard) (*db.ScriptText, error, error) {
	g, known := editorial.Find(b.Genre)
	if !known {
		return nil, nil, e.newNumbers(b)
	}
	problems := editorial.Check(b.script(), textRules(root, e.before.Language, g, e.facts, e.given, e.policy.cta.Applied))
	var blocked error
	for _, p := range problems {
		if p.Level == editorial.Block {
			blocked = fmt.Errorf("%s. %s", p.Why, p.Fix)
			break
		}
	}
	if e.text == nil {
		return nil, blocked, nil
	}
	review := ReadReview(e.text)
	old, now := e.story.parts(), b.parts()
	for _, p := range review.Problems {
		if text, ok := now[p.Scene]; p.By != "" && ok && text == old[p.Scene] {
			problems = append(problems, p)
		}
	}
	if review.Problems = problems; problems == nil {
		review.Problems = []editorial.Problem{}
	}
	raw, err := json.Marshal(review)
	if err != nil {
		return nil, nil, err
	}
	text := *e.text
	text.Review, text.Approved = string(raw), false
	if text.Previous == "" && b.listing() != e.story.listing() {
		text.Previous = e.before.ScriptJSON
	}
	return &text, blocked, nil
}

// newNumbers guards a script of the old route: an edit may not add a number the evidence does not have.
func (e StoryEditor) newNumbers(b topicStoryboard) error {
	if e.facts == nil || e.fiction {
		return nil
	}
	before := append(e.story.narration(), e.story.HookText, e.story.CaptionText)
	rules := editorial.Rules{Report: e.facts, Given: slices.Concat(e.given, before)}
	for _, line := range append(b.narration(), b.HookText, b.CaptionText) {
		if p := rules.Numbers("", line); len(p) > 0 {
			return fmt.Errorf("%s. %s", p[0].Why, p[0].Fix)
		}
	}
	return nil
}

func confirmed(t *db.ScriptText) *db.ScriptText {
	if t == nil {
		return nil
	}
	out := *t
	out.Approved, out.Previous = true, ""
	return &out
}

// approveText confirms a text without footage first and looks for its shots after that.
func (e Engine) approveText(ctx context.Context, boot string, p RenderPlan) (RunSummary, error) {
	var sum RunSummary
	before := p.before
	if p.text != nil && p.text.Previous != "" && p.raw != before.ScriptJSON { // an edit came together with the approval
		if err := p.SaveDraft(ctx, e.Store, e.now()); err != nil {
			return sum, ErrScriptChanged
		}
		v, err := e.Store.GetVariantView(ctx, before.ID)
		if err != nil {
			return sum, err
		}
		before = v.Variant
	}
	if err := e.Store.ApproveScript(ctx, before, e.now()); err != nil {
		return sum, ErrScriptChanged
	}
	return e.finishScript(ctx, boot, before.ID)
}

// RestoreScript brings back the version from before the unconfirmed edits.
func RestoreScript(ctx context.Context, s *db.Store, root, id, revision string, now time.Time) error {
	v, err := openDraft(ctx, s, id, revision)
	if err != nil {
		return err
	}
	editor, err := OpenStory(ctx, s, id)
	if err != nil {
		return err
	}
	if editor.Edit.Revision != revision {
		return ErrScriptChanged
	}
	if editor.text == nil || editor.text.Previous == "" {
		return errors.New("попередньої версії немає")
	}
	var old topicStoryboard
	if err := json.Unmarshal([]byte(editor.text.Previous), &old); err != nil || strings.TrimSpace(old.HookText) == "" {
		return errors.New("попередню версію пошкоджено")
	}
	text, _, err := editor.reviewed(root, old)
	if err != nil {
		return err
	}
	text.Previous = ""
	if err := s.SaveStoryboard(ctx, v.Variant, old.TopicID, old.ShotIDs, editor.text.Previous, old.HookSummary, true, text, now); err != nil {
		return ErrScriptChanged
	}
	return nil
}
