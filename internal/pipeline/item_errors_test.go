package pipeline

import (
	"errors"
	"testing"

	"farms/internal/models"
	"farms/internal/runner"
)

// A file the adapter rejected keeps its INVALID_MEDIA code instead of becoming a transient retry.
func TestItemFailureKeepsAdapterCode(t *testing.T) {
	out := runner.Outcome{Result: &models.AdapterResult{OK: true, Items: []models.AdapterItemResult{
		{ItemID: "a", OK: true},
		{ItemID: "b", OK: false, ErrorCode: "INVALID_MEDIA", ErrorReason: "немає звуку"},
		{ItemID: "c", OK: false},
	}}}
	if itemFailure(out, "a") != nil || itemFailure(runner.Outcome{}, "b") != nil {
		t.Fatal("a successful item or a missing result is not a failure")
	}
	var item adapterItemError
	if err := itemFailure(out, "b"); !errors.As(err, &item) || item.code != models.CoreErrInvalidMedia || err.Error() != "немає звуку" {
		t.Fatal(err)
	}
	if err := itemFailure(out, "c"); !errors.As(err, &item) || item.code != models.CoreErrTransient {
		t.Fatal("an item without a code stays retryable", err)
	}
}
