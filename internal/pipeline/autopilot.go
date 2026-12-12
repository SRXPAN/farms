package pipeline

import (
	"context"
	"errors"
	"fmt"
	"time"

	"farms/internal/db"
)

// RunAutoTopics never consumes pending donors. New videos and approvals stay in topic scope.
func RunAutoTopics(ctx context.Context, o PassOptions) error {
	topics, err := o.Store.AutoTopics(ctx)
	if err != nil || len(topics) == 0 {
		return err
	}
	return withLockedEngine(ctx, o, func(e *Engine, boot string) error {
		var problems []error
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
			err = autoGenerate(ctx, t, func() (int, error) {
				if _, err := e.scoutTopic(ctx, t.ID); err != nil {
					return 0, err
				}
				shots, err := e.Store.ListCleanTopicShots(ctx, t.ID)
				return len(shots), err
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

func autoGenerate(ctx context.Context, t db.AutoTopic, scout func() (int, error), generate func() error) error {
	minShots := max(t.Min, storyMinShots)
	if t.Clean < minShots {
		n, err := scout()
		if err != nil {
			return err
		}
		if n < minShots {
			return fmt.Errorf("clean shots %d/%d", n, minShots)
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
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
