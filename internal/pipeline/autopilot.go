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

// RunAutoTopics only consumes donors with an explicit active subscription.
func RunAutoTopics(ctx context.Context, o PassOptions) error {
	topics, err := o.Store.AutoTopics(ctx)
	if err != nil {
		return err
	}
	sources, err := o.Store.SubscribedWork(ctx, time.Now())
	if err != nil {
		return err
	}
	if len(topics) == 0 && len(sources) == 0 {
		pending, err := o.Store.HasGeoClones(ctx)
		if err != nil || !pending {
			return err
		}
	}
	return withLockedEngine(ctx, o, func(e *Engine, boot string) error {
		// Videos interrupted by a shutdown or a network failure are finished before new ones start.
		unfinished, err := e.Store.UnfinishedAutoVariants(ctx, time.Now())
		if err != nil {
			return err
		}
		_, err = e.runScoped(ctx, boot, slices.Sorted(maps.Keys(unfinished)), false)
		_, donorErr := e.runSubscriptions(ctx, boot, sources)
		problems := []error{err, donorErr}
		for _, t := range topics {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err := e.checkSpace(ctx); err != nil {
				return err
			}
			ok, err := e.Store.CanRunTopic(ctx, t, time.Now())
			if err != nil {
				return err
			}
			if !ok {
				continue
			}
			topic, err := e.Store.GetTopic(ctx, t.ID)
			if err == nil {
				route, routeErr := e.Store.GeoRouteFor(ctx, topic.BrandID, t.ID, "", e.now())
				if errors.Is(routeErr, db.ErrGeoPaused) {
					continue
				}
				if routeErr != nil {
					return routeErr
				}
				if route.Preset != "" {
					t.Preset = route.Preset
				}
				err = ValidateTopicLanguage(ctx, o, topic)
			}
			if err != nil {
				problems = append(problems, err)
				if e.alert != nil {
					e.alert(ctx, "lang:"+t.ID, "Перевірте мову та модель озвучки · "+t.ID)
				}
				continue
			}
			if _, researchErr := e.evidence(ctx, topic, ""); researchErr != nil {
				problems = append(problems, researchErr)
				continue
			}
			ran := false
			if topic.Genre != "" {
				ran, err = e.autoStory(ctx, boot, topic, t)
			} else {
				err = autoGenerate(ctx, t, func() (int, int, error) {
					if _, err := e.scoutTopic(ctx, t.ID); err != nil {
						return 0, 0, err
					}
					return e.Store.ShotStock(ctx, t.ID)
				}, func() error {
					gen, _, err := e.generateAndRender(ctx, boot, t.ID, 1)
					ran = len(gen.Created) > 0
					return err
				})
			}
			if ran {
				_ = e.Store.MarkTopicRan(ctx, t.ID, time.Now())
			}
			if err != nil {
				problems = append(problems, fmt.Errorf("%s: automatic generation failed", t.ID))
				if e.alert != nil {
					e.alert(ctx, "auto:"+t.ID, "Не вдалося створити ролик · "+t.ID)
				}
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
// Never silently produce another automatic video from a fully recycled pool.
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
	if fresh == 0 {
		return errors.Join(errors.New("немає свіжих шотів після пошуку"), problem)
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
