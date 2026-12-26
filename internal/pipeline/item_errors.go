package pipeline

import (
	"context"
	"time"

	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/runner"
)

// adapterItemError keeps the code a batch adapter reported for one item, so a rejected file is
// not retried as if the network had failed.
type adapterItemError struct {
	code   models.CoreErrorCode
	reason string
}

func (e adapterItemError) Error() string { return e.reason }

// itemFailure returns the failure of itemID in a finished batch, or nil when it succeeded.
func itemFailure(out runner.Outcome, itemID string) error {
	if out.Result == nil {
		return nil
	}
	for _, it := range out.Result.Items {
		if it.ItemID != itemID || it.OK {
			continue
		}
		code := models.CoreErrorCode(it.ErrorCode)
		if code == "" {
			code = models.CoreErrTransient
		}
		reason := it.ErrorReason
		if reason == "" {
			reason = "адаптер відхилив файл"
		}
		return adapterItemError{code: code, reason: reason}
	}
	return nil
}

const llmPause = 15 * time.Minute

// llmFailure records why an LLM step stopped. A pause by our own token shield is not a failed
// attempt: the job waits at its checkpoint and spends no retry.
func (e *Engine) llmFailure(ctx context.Context, table db.EntityTable, id, active string, code models.CoreErrorCode, err error) {
	if db.LLMPaused(err) {
		_ = e.Store.DeferJob(ctx, table, id, active, err.Error(), e.now(), e.now().Add(llmPause))
		return
	}
	_, _ = e.Store.RecordFailure(ctx, table, id, active, code, err.Error(), e.now())
}
