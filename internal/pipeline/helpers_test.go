package pipeline

import (
	"errors"
	"fmt"
	"testing"
)

func TestWatchdogReasonOnce(t *testing.T) {
	const detail = "перевищено тайм-аут адаптера (watchdog)"
	cause := errors.New(detail)
	wrapped := fmt.Errorf("CORE_TIMEOUT: %w", cause)
	for _, reason := range []string{"", detail, " (" + detail + ") "} {
		got := errWithReason("faster-whisper", wrapped, reason)
		if got.Error() != "faster-whisper: CORE_TIMEOUT: "+detail || !errors.Is(got, cause) {
			t.Fatalf("unexpected error: %v", got)
		}
	}
	if got := errWithReason("adapter", cause, "extra").Error(); got != "adapter: "+detail+" (extra)" {
		t.Fatal(got)
	}
}
