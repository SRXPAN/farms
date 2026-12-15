package pipeline

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"farms/internal/db"
	"farms/internal/monetize"
)

// maxScoutRounds bounds the searches of one refill. Every round uses other search words.
const maxScoutRounds = 3

// RunAutoTopics never consumes pending donors. New videos and approvals stay in topic scope.
func RunAutoTopics(ctx context.Context, o PassOptions) error {
	topics, err := o.Store.AutoTopics(ctx)
	if err != nil || len(topics) == 0 {
		return err
	}
	return withLockedEngine(ctx, o, func(e *Engine, boot string) error {
		// Videos interrupted by a shutdown or a network failure are finished before new ones start.
		unfinished, err := e.Store.UnfinishedAutoVariants(ctx, time.Now())
		if err != nil {
			return err
		}
		_, err = e.runScoped(ctx, boot, slices.Sorted(maps.Keys(unfinished)), false)
		problems := []error{err}
		for _, t := range topics {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err := e.checkSpace(ctx); err != nil {
				return err
			}
			ok, err := e.Store.ReserveTopic(ctx, t, time.Now())
			if err != nil {
				return err
			}
			if !ok {
				continue
			}
			err = autoGenerate(ctx, t, func() (int, int, error) {
				if _, err := e.scoutTopic(ctx, t.ID); err != nil {
					return 0, 0, err
				}
				return e.Store.ShotStock(ctx, t.ID)
			}, func() error {
				_, _, err := e.generateAndRender(ctx, boot, t.ID, 1)
				return err
			})
			if err != nil {
				problems = append(problems, fmt.Errorf("%s: automatic generation failed", t.ID))
				o.Bot.Notify(ctx, "auto:"+t.ID, "Не вдалося створити ролик · "+t.ID, "")
			}
		}
		// Operator approval may have happened between ticks.
		scope, err := o.Store.ReadyAutoVariants(ctx)
		e.scope = scope
		if err != nil {
			return err
		}
		if len(e.scope) > 0 {
			problems = append(problems, e.scheduleAndExportReady(ctx, &RunSummary{}))
		}
		return errors.Join(problems...)
	})
}

// autoGenerate refills the footage when too few shots are left that never appeared in a video.
// A topic with nothing new to find keeps working with its least used clean shots.
func autoGenerate(ctx context.Context, t db.AutoTopic, scout func() (clean, fresh int, err error), generate func() error) error {
	need := max(t.Min, monetize.PresetFor(t.Preset).MinShots)
	clean, fresh := t.Clean, t.Fresh
	var problem error
	for round := 0; fresh < need && round < maxScoutRounds; round++ {
		c, f, err := scout()
		if err != nil {
			problem = err
			break
		}
		clean, fresh = c, f
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if clean < need {
		return errors.Join(fmt.Errorf("clean shots %d/%d", clean, need), problem)
	}
	return generate()
}

func DraftReply(ctx context.Context, o PassOptions, comment string) (string, error) {
	var text string
	err := withLockedEngine(ctx, o, func(e *Engine, _ string) error {
		var err error
		text, err = e.LLM.DraftReply(ctx, comment)
		return err
	})
	return text, err
}
