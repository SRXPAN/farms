package pipeline

import (
	"context"
	"errors"

	"farms/internal/db"
)

// Recheck looks at the same finished file once more. It never repairs anything: the owner has asked for an answer,
// not for another video. Nothing is written, voiced or rendered again.
func Recheck(ctx context.Context, o PassOptions, id, revision string) (RunSummary, error) {
	var sum RunSummary
	v, err := o.Store.GetVariantView(ctx, id)
	if err != nil {
		return sum, err
	}
	if revision == "" || RemountRevision(v) != revision {
		return sum, ErrScriptChanged
	}
	err = withLockedEngine(ctx, o, func(e *Engine, boot string) error { return e.recheck(ctx, boot, v.Variant) })
	return sum, err
}

func (e Engine) recheck(ctx context.Context, boot string, v db.Variant) error {
	if err := e.Store.ReopenCheck(ctx, v, e.now()); err != nil {
		return err
	}
	e.scope = map[string]bool{v.ID: true}
	if err := e.validateRenderedPass(ctx, boot, nil); err != nil {
		return err
	}
	done, err := e.Store.GetVariantView(ctx, v.ID)
	if err == nil && done.Status != "REVIEW_BUFFER" && done.Status != "READY" {
		err = errors.New("перевірку не завершено, вона повториться з наступним проходом ферми")
	}
	return err
}
