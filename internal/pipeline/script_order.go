package pipeline

import (
	"context"
	"errors"
	"fmt"

	"farms/internal/db"
)

// textFirst returns the step that makes one more script of an order. An approved text of the same order
// that still waits for its footage is taken before a new one is written.
func (e *Engine) textFirst(ctx context.Context, topicID string, order StoryOrder) (func() (GenerateResult, error), error) {
	w, err := e.newStoryWriter(ctx, topicID, order)
	if err != nil {
		return nil, err
	}
	var ready []string
	if !order.Hold {
		if ready, err = e.Store.ApprovedScripts(ctx, order.key(topicID)); err != nil {
			return nil, err
		}
	}
	return func() (GenerateResult, error) {
		var res GenerateResult
		if len(ready) > 0 {
			res.Created, ready = ready[:1:1], ready[1:]
			res.Warnings = []string{"Узято готовий текст цього замовлення"}
			return res, nil
		}
		if e.script != nil {
			e.script.set(ScriptWriting)
		}
		id, open, warnings, err := w.write(ctx)
		res.Warnings = warnings
		if err != nil {
			return res, err
		}
		res.Created = []string{id}
		if open && !order.Hold {
			res.Warnings = append(res.Warnings, "Редактура має зауваження: текст чекає на вас у студії «Сценарій»")
		}
		return res, nil
	}, nil
}

// finishOrder makes videos of the approved texts. A text with open remarks waits for its author, and one
// failed video does not take the others with it.
func (e *Engine) finishOrder(ctx context.Context, boot string, ids []string) (RunSummary, error) {
	var ready, waiting []string
	var problems []error
	for _, id := range ids {
		text, err := e.Store.ScriptText(ctx, id)
		if err != nil {
			return RunSummary{}, err
		}
		if text == nil || !text.Approved {
			continue
		}
		if err := e.giveShots(ctx, id); err != nil {
			if ctx.Err() != nil {
				return RunSummary{}, ctx.Err()
			}
			if gap := (footageGap{}); errors.As(err, &gap) {
				waiting = append(waiting, gap.reason)
				continue
			}
			problems = append(problems, fmt.Errorf("%s: %w", id, err))
			continue
		}
		ready = append(ready, id)
	}
	if e.script != nil {
		e.script.set("")
	}
	sum, err := e.runScoped(ctx, boot, ready, false)
	sum.Warnings = append(sum.Warnings, waiting...)
	return sum, errors.Join(append(problems, err)...)
}

// autoStory is the scheduled video of a topic that has a genre: the text first, footage after it. A text
// that waits for its author or for footage is never doubled by a new one. It reports whether the topic
// has had its turn.
func (e *Engine) autoStory(ctx context.Context, boot string, topic db.Topic) (bool, error) {
	order := StoryOrder{Genre: topic.Genre, Count: 1}
	if waits, err := e.Store.ScriptWaits(ctx, order.key(topic.ID)); err != nil || waits {
		return false, err
	}
	next, err := e.textFirst(ctx, topic.ID, order)
	if err != nil {
		return false, err
	}
	gen, err := next()
	if err != nil {
		return false, err
	}
	text, err := e.Store.ScriptText(ctx, gen.Created[0])
	if err != nil || text == nil || !text.Approved {
		return err == nil, err
	}
	// The scenes themselves say what is missing, so nothing is downloaded for the topic in general.
	_, err = e.finishOrder(ctx, boot, gen.Created)
	return err == nil, err
}
