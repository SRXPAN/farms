package models

import (
	"strings"
	"testing"
	"time"
)

func TestStateTransitions(t *testing.T) {
	if !CanTransitionSource(SourcePending, SourceDownloading) || CanTransitionSource(SourcePending, SourceClipped) {
		t.Errorf("unexpected source transition validation")
	}
	if !CanTransitionClip(ClipPending, ClipCutting) || CanTransitionClip(ClipReady, ClipCutting) {
		t.Errorf("unexpected clip transition validation")
	}
	if !CanTransitionVariant(VariantMutated, VariantRendering) || CanTransitionVariant(VariantPending, VariantReady) {
		t.Errorf("unexpected variant transition validation")
	}
	if !CanTransitionPublication(PubScheduled, PubExported) || !CanTransitionPublication(PubPublished, PubSuperseded) {
		t.Errorf("unexpected publication transition validation")
	}
	if CanTransitionPublication(PubSuperseded, PubScheduled) {
		t.Errorf("SUPERSEDED should not transition back to SCHEDULED")
	}
	if !CanTransitionAccount(AccountActive, AccountBanned) || CanTransitionAccount(AccountBanned, AccountActive) {
		t.Errorf("BANNED account must stay terminal")
	}
}

func TestCalmCheckpoints(t *testing.T) {
	if got, ok := CalmSourceCheckpoint(SourceDownloading); !ok || got != SourcePending {
		t.Errorf("CalmSourceCheckpoint(DOWNLOADING)=%q,%v", got, ok)
	}
	if got, ok := CalmSourceCheckpoint(SourceTranscribing); !ok || got != SourceTriaged {
		t.Errorf("CalmSourceCheckpoint(TRANSCRIBING)=%q,%v", got, ok)
	}
	if got, ok := CalmClipCheckpoint(ClipCutting); !ok || got != ClipPending {
		t.Errorf("CalmClipCheckpoint(CUTTING)=%q,%v", got, ok)
	}
	if got, ok := CalmVariantCheckpoint(VariantMutating); !ok || got != VariantPending {
		t.Errorf("CalmVariantCheckpoint(MUTATING)=%q,%v", got, ok)
	}
	if got, ok := CalmVariantCheckpoint(VariantRendering); !ok || got != VariantMutated {
		t.Errorf("CalmVariantCheckpoint(RENDERING)=%q,%v", got, ok)
	}
	if got, ok := CalmVariantCheckpoint(VariantValidating); !ok || got != VariantRendered {
		t.Errorf("CalmVariantCheckpoint(VALIDATING)=%q,%v", got, ok)
	}
	if got, ok := CalmPublicationCheckpoint(PubPublishing); !ok || got != PubScheduled {
		t.Errorf("CalmPublicationCheckpoint(PUBLISHING)=%q,%v", got, ok)
	}
	if _, ok := CalmVariantCheckpoint(VariantReady); ok {
		t.Errorf("READY should not have a calm checkpoint")
	}
}

func TestBackoffAndRetryableErrors(t *testing.T) {
	if !IsRetryableError(CoreErrTimeout) || !IsRetryableError(CoreErrTransient) {
		t.Errorf("TIMEOUT and TRANSIENT_ERROR must be retryable")
	}
	for _, nonRetry := range []CoreErrorCode{
		CoreErrInvalidMedia,
		CoreErrNeedsHuman,
		CoreErrContentRejected,
		CoreErrUnsupportedSource,
		CoreErrVerifyIfPublished,
	} {
		if IsRetryableError(nonRetry) {
			t.Errorf("%s must not be retryable", nonRetry)
		}
	}

	if got := BackoffDuration(1); got != 30*time.Second {
		t.Errorf("attempt 1 = %v, want 30s", got)
	}
	if got := BackoffDuration(2); got != 60*time.Second {
		t.Errorf("attempt 2 = %v, want 60s", got)
	}
	if got := BackoffDuration(3); got != 120*time.Second {
		t.Errorf("attempt 3 = %v, want 120s", got)
	}
}

func TestIsValidSafeID(t *testing.T) {
	valid := []string{"brand_01", "src-abc123", "pub_0001", "a"}
	for _, id := range valid {
		if !IsValidSafeID(id) {
			t.Errorf("expected %q to be valid safe ID", id)
		}
	}

	invalid := []string{
		"",
		"..",
		"../etc",
		"brand.01",
		"brand.",
		"@handle",
		"with space",
		"кирилиця",
		"a:b",
		strings.Repeat("x", 65),
	}
	for _, id := range invalid {
		if IsValidSafeID(id) {
			t.Errorf("expected %q to be rejected as unsafe ID", id)
		}
	}
}
