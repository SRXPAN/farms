package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"farms/internal/db"
	"farms/internal/research"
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
	if len(sb.ShotIDs) == 0 {
		pool, pinned, err := e.footageFor(ctx, id, sb)
		if err != nil {
			return err
		}
		pickByTags(&sb, pool, pinned)
		e.matchShots(ctx, v.BrandID, v.Language, &sb, pool, pinned)
		sb.ShotIDs = make([]string, len(sb.Scenes))
		for i, sc := range sb.Scenes {
			sb.ShotIDs[i] = pool[sc.Shot-1].ID
		}
	}
	raw, err := json.Marshal(sb)
	if err != nil {
		return err
	}
	if err := e.Store.SaveStoryboard(ctx, v.Variant, sb.TopicID, sb.ShotIDs, string(raw), sb.HookSummary, false, text, e.now()); err != nil {
		return fmt.Errorf("кадри не призначено, текст збережено: %w", err)
	}
	return nil
}

// footageFor searches until every scene can have its own shot.
func (e *Engine) footageFor(ctx context.Context, id string, sb topicStoryboard) ([]db.TopicShot, bool, error) {
	tags, err := e.Store.ClientShotTags(ctx, id)
	if err != nil {
		return nil, false, err
	}
	var camp *db.Campaign
	if tags != "" {
		camp = &db.Campaign{ShotTags: tags}
	}
	for round := 0; ; round++ {
		pool, pinned, _, err := e.storyPool(ctx, sb.TopicID, camp)
		if err != nil {
			return nil, false, err
		}
		if len(pool) >= len(sb.Scenes) {
			return pool, pinned, nil
		}
		if round == makeScoutRounds {
			return nil, false, fmt.Errorf("текст готовий і збережений, але %w: %d з %d. Додайте кадри й запустіть його знову", errFewShots, len(pool), len(sb.Scenes))
		}
		if e.script != nil {
			e.script.set(ScriptFootage)
		}
		if _, err := e.scoutTopic(ctx, sb.TopicID); err != nil {
			return nil, false, fmt.Errorf("текст готовий і збережений, пошук кадрів не вдався: %w", err)
		}
	}
}

// pickByTags gives every scene the free shot whose tags say the most about its picture. Equal shots keep
// the order of the pool: a pinned one opens the video, the least used go first.
func pickByTags(sb *topicStoryboard, pool []db.TopicShot, pinned bool) {
	taken := make([]bool, len(pool))
	for i := range sb.Scenes {
		sc := &sb.Scenes[i]
		best, score := -1, -1
		for j, sh := range pool {
			if taken[j] {
				continue
			}
			shared, _ := research.Overlap(sc.Visual+" "+strings.Join(sc.Keywords, " "), strings.Join(sh.VisualTags, " "))
			if i == 0 && j == 0 && pinned {
				shared = 1 << 20
			}
			if shared > score {
				best, score = j, shared
			}
		}
		taken[best], sc.Shot = true, best+1
	}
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
