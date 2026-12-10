package pipeline

import (
	"context"
)

// RunVariants renders, validates, schedules and exports ONLY the given variants — e.g. the videos a
// Topics «Generate Video» just created, or one variant pushed with «Retry now». No ingestion,
// transcription, clip cutting or foreign variants run, so a slow donor waiting in the Sources queue
// can never delay or time out a topic render (regression B8). Runs under data/factory.lock.
func RunVariants(ctx context.Context, o PassOptions, variantIDs []string) (RunSummary, error) {
	var sum RunSummary
	err := withLockedEngine(ctx, o, func(eng *Engine, bootID string) error {
		eng.scope = make(map[string]bool, len(variantIDs))
		for _, id := range variantIDs {
			eng.scope[id] = true
		}
		var rErr error
		sum, rErr = eng.runScoped(ctx, bootID)
		return rErr
	})
	return sum, err
}

// runScoped is RunOnce restricted to the variant stages; e.scope filters every list.
func (e *Engine) runScoped(ctx context.Context, bootID string) (RunSummary, error) {
	var sum RunSummary
	if err := e.processMutatedVariants(ctx, bootID, &sum); err != nil {
		return sum, err
	}
	if err := e.processRenderedVariants(ctx, bootID); err != nil {
		return sum, err
	}
	return sum, e.scheduleAndExportReady(ctx, &sum)
}

// inScope reports whether a variant belongs to the current targeted run (always true for a full pass).
func (e *Engine) inScope(variantID string) bool {
	return e.scope == nil || e.scope[variantID]
}
