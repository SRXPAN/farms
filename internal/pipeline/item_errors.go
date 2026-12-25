package pipeline

import (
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
