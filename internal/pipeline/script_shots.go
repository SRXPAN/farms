package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

var errNotApproved = errors.New("спершу схваліть текст сценарію")

// giveShots finds footage for a text that is already approved. A failed search leaves the text approved
// and waiting, with the reason next to it for an author who comes back later.
func (e *Engine) giveShots(ctx context.Context, id string) error {
	err := e.assignShots(ctx, id)
	if err != nil && !errors.Is(err, errNotApproved) && ctx.Err() == nil {
		return errors.Join(err, e.Store.NoteScript(ctx, id, err.Error()))
	}
	return err
}

// assignShots asks no model to write: the words stay exactly as they were read.
func (e *Engine) assignShots(ctx context.Context, id string) error {
	v, err := e.Store.GetVariantView(ctx, id)
	if err != nil {
		return err
	}
	text, err := e.Store.ScriptText(ctx, id)
	if err != nil {
		return err
	}
	var sb topicStoryboard
	if err := json.Unmarshal([]byte(v.ScriptJSON), &sb); err != nil {
		return err
	}
	if text == nil || !text.Approved || !v.StoryboardHold || len(sb.Scenes) == 0 {
		return errNotApproved
	}
	if err := e.checkEvidence(ctx, id, sb); err != nil {
		return err
	}
	note, hold := "", false
	report, _, err := videoEvidence(ctx, e.Store, id)
	if err != nil {
		return err
	}
	t, err := e.Store.GetTopic(ctx, sb.TopicID)
	if err != nil {
		return err
	}
	set := e.stageFor(ctx, v.BrandID, sb.Style, sb.Genre, report, []string{t.Query, t.AngleBrief, ReadReview(text).Brief}, strings.Join(sb.narration(), " "))
	if len(sb.ShotIDs) == 0 {
		if !sb.planned() { // a text from before the plan of the show
			sb.plan(set)
		}
		cast, err := newCasting(ctx, e, v.ID, v.BrandID, &sb)
		if err != nil {
			return err
		}
		if err := cast.run(ctx); err != nil {
			return fmt.Errorf("текст готовий і збережений, %w", err)
		}
		sb.cover(set)
		sb.takePicks()
		if note = sb.waits(); note != "" {
			if hold = true; cast.note != "" {
				note += ". Пошук: " + cast.note
			}
		}
	}
	if why := sb.stageGap(set.order.Host, func() bool { return e.canTalk(ctx, v.BrandID) }); why != "" {
		note, hold = strings.TrimPrefix(note+"; "+why, "; "), true
	}
	raw, err := json.Marshal(sb)
	if err != nil {
		return err
	}
	if err := e.Store.SaveStoryboard(ctx, v.Variant, sb.TopicID, sb.ShotIDs, string(raw), sb.HookSummary, hold, text, e.now()); err != nil {
		return fmt.Errorf("кадри не призначено, текст збережено: %w", err)
	}
	if hold {
		return footageGap{"текст готовий і збережений; " + note}
	}
	return nil
}

// finishScript turns an approved text into a video up to its private review.
func (e *Engine) finishScript(ctx context.Context, boot, id string) (RunSummary, error) {
	if err := e.giveShots(ctx, id); err != nil {
		return RunSummary{}, err
	}
	if e.script != nil {
		e.script.set("")
	}
	return e.renderOne(ctx, boot, id)
}
