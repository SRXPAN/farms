package pipeline

import (
	"context"
	"errors"
)

// GenerateAndRender keeps the daemon lock across storyboard creation and rendering.
func GenerateAndRender(ctx context.Context, o PassOptions, topicID string, count int) (GenerateResult, RunSummary, error) {
	var gen GenerateResult
	var sum RunSummary
	err := withLockedEngine(ctx, o, func(e *Engine, bootID string) error {
		var err error
		gen, sum, err = e.generateAndRender(ctx, bootID, topicID, count)
		return err
	})
	return gen, sum, err
}

// errFewShots stops a storyboard before any model call.
var errFewShots = errors.New("замало прийнятих планів")

// makeScoutRounds caps the footage searches before one script.
const makeScoutRounds = 2

// orderWithFootage writes one script and searches footage only when the topic has too few clean
// shots. A held script waits for its author instead of the next pass.
func (e *Engine) orderWithFootage(ctx context.Context, topicID string, order StoryOrder) (GenerateResult, error) {
	var warnings []string
	for round := 0; ; round++ {
		gen, err := e.orderStories(ctx, topicID, 1, order)
		if errors.Is(err, errFewShots) && round < makeScoutRounds {
			if e.script != nil && order.Hold {
				e.script.set(ScriptFootage)
			}
			res, scoutErr := e.scoutTopic(ctx, topicID)
			warnings = append(warnings, res.Warnings...)
			if scoutErr == nil {
				continue
			}
			err = scoutErr
		}
		gen.Warnings = append(warnings, gen.Warnings...)
		return gen, err
	}
}

func (e *Engine) generateAndRender(ctx context.Context, bootID, topicID string, count int) (GenerateResult, RunSummary, error) {
	if t, err := e.Store.GetTopic(ctx, topicID); err != nil {
		return GenerateResult{}, RunSummary{}, err
	} else if t.Genre != "" {
		return e.makeOrder(ctx, bootID, topicID, StoryOrder{Genre: t.Genre, Count: count})
	}
	gen, err := e.generateTopicVideos(ctx, topicID, count)
	// A later storyboard can fail after earlier variants were committed.
	sum, runErr := e.runScoped(ctx, bootID, gen.Created, false)
	sum.Warnings = append(sum.Warnings, gen.Warnings...)
	return gen, sum, errors.Join(err, runErr)
}

// RetryJob consumes the backoff only after acquiring the daemon lock and building the engine.
func RetryJob(ctx context.Context, o PassOptions, entity, id string) (RunSummary, error) {
	var sum RunSummary
	err := withLockedEngine(ctx, o, func(e *Engine, bootID string) error {
		var err error
		sum, err = e.retryJob(ctx, bootID, entity, id)
		return err
	})
	return sum, err
}

func (e *Engine) retryJob(ctx context.Context, bootID, entity, id string) (RunSummary, error) {
	status, err := e.Store.RetryNow(ctx, entity, id, e.now())
	if err != nil {
		return RunSummary{}, err
	}
	if entity == "variant" {
		return e.runScoped(ctx, bootID, []string{id}, status == "PENDING")
	}
	source, err := e.Store.SourceOf(ctx, entity, id)
	if err != nil {
		return RunSummary{}, err
	}
	// The press is about this donor video: neither the rest of the queue nor the plan of posts belongs to it.
	only := *e
	only.sourceScope, only.sourcesOnly, only.noPlan = map[string]bool{source: true}, true, true
	return only.RunOnce(ctx, bootID, false)
}

// Use a value receiver so the ID filter cannot leak into subsequent passes.
func (e Engine) runScoped(ctx context.Context, bootID string, ids []string, pending bool) (RunSummary, error) {
	var sum RunSummary
	if len(ids) == 0 {
		return sum, nil
	}
	e.scope = make(map[string]bool, len(ids))
	for _, id := range ids {
		e.scope[id] = true
	}
	if pending {
		if err := e.processPendingVariants(ctx, bootID, &sum); err != nil {
			return sum, err
		}
	}
	if err := e.processMutatedVariants(ctx, bootID, &sum); err != nil {
		return sum, err
	}
	if err := e.processRenderedVariants(ctx, bootID); err != nil {
		return sum, err
	}
	return sum, e.scheduleAndExportReady(ctx, &sum)
}

func (e *Engine) sourceInScope(id string) bool {
	if e.sourceScope != nil && !e.sourceScope[id] {
		return false
	}
	brands := e.subscriptions[id]
	return brands == nil || len(brands) > 0 && (e.brand == "" || brands[e.brand])
}

// Pass by value so neither source nor variant filters leak into the topic pass.
func (e Engine) runSubscriptions(ctx context.Context, boot string, ids map[string]bool) (RunSummary, error) {
	if len(ids) == 0 {
		return RunSummary{}, nil
	}
	e.sourceScope = ids
	return e.RunOnce(ctx, boot, false)
}

// RunSources imports only the listed donor videos: download, transcript and clips. Videos of brands
// that subscribe to a donor are finished as well, exactly like in an autopilot cycle.
func RunSources(ctx context.Context, o PassOptions, ids map[string]bool) (RunSummary, error) {
	var sum RunSummary
	if len(ids) == 0 {
		return sum, nil
	}
	err := withLockedEngine(ctx, o, func(e *Engine, bootID string) error {
		var err error
		sum, err = e.runSubscriptions(ctx, bootID, ids)
		return err
	})
	return sum, err
}

// inScope reports whether a variant belongs to the current targeted run (always true for a full pass).
func (e *Engine) inScope(variantID, brandID string) bool {
	return (e.scope == nil || e.scope[variantID]) && (e.brand == "" || e.brand == brandID)
}
