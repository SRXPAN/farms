package models

import (
	"regexp"
	"time"
)

// MaxRetries is the retry ceiling before a job enters QUARANTINE.
const MaxRetries = 3

var safeIDRegexp = regexp.MustCompile(`^[a-z0-9_-]{1,64}$`)

// IsValidSafeID checks that id contains only safe ASCII path characters (^[a-z0-9_-]{1,64}$).
func IsValidSafeID(id string) bool {
	return safeIDRegexp.MatchString(id)
}

// SourceStatus represents the lifecycle state of a donor source.
type SourceStatus string

const (
	SourcePending      SourceStatus = "PENDING"
	SourceDownloading  SourceStatus = "DOWNLOADING"
	SourceTriaged      SourceStatus = "TRIAGED"
	SourceTranscribing SourceStatus = "TRANSCRIBING"
	SourceClipped      SourceStatus = "CLIPPED"
	SourceFailed       SourceStatus = "FAILED"
	SourceQuarantine   SourceStatus = "QUARANTINE"
)

// ClipStatus represents the lifecycle state of a cut source_clip segment.
type ClipStatus string

const (
	ClipPending    ClipStatus = "PENDING"
	ClipCutting    ClipStatus = "CUTTING"
	ClipReady      ClipStatus = "READY"
	ClipFailed     ClipStatus = "FAILED"
	ClipQuarantine ClipStatus = "QUARANTINE"
)

// VariantStatus represents the lifecycle state of a brand-specific video variant.
type VariantStatus string

const (
	VariantPending      VariantStatus = "PENDING"
	VariantMutating     VariantStatus = "MUTATING"
	VariantMutated      VariantStatus = "MUTATED"
	VariantRendering    VariantStatus = "RENDERING"
	VariantRendered     VariantStatus = "RENDERED"
	VariantValidating   VariantStatus = "VALIDATING"
	VariantReviewBuffer VariantStatus = "REVIEW_BUFFER"
	VariantReady        VariantStatus = "READY"
	VariantFailed       VariantStatus = "FAILED"
	VariantQuarantine   VariantStatus = "QUARANTINE"
)

// PublicationStatus represents the distribution state of a platform publication.
type PublicationStatus string

const (
	PubCancelled      PublicationStatus = "CANCELLED"
	PubDraft          PublicationStatus = "DRAFT_UPLOADED"
	PubActionRequired PublicationStatus = "ACTION_REQUIRED"
	PubScheduled      PublicationStatus = "SCHEDULED"
	PubPublishing     PublicationStatus = "PUBLISHING"
	PubExported       PublicationStatus = "EXPORTED"
	PubPublished      PublicationStatus = "PUBLISHED"
	PubFailed         PublicationStatus = "FAILED"
	PubNeedsHuman     PublicationStatus = "NEEDS_HUMAN"
	PubQuarantine     PublicationStatus = "QUARANTINE"
	PubSuperseded     PublicationStatus = "SUPERSEDED"
)

// AccountStatus represents the operational state of a platform_account.
type AccountStatus string

const (
	AccountNew        AccountStatus = "NEW"
	AccountWarmingUp  AccountStatus = "WARMING_UP"
	AccountActive     AccountStatus = "ACTIVE"
	AccountCooldown   AccountStatus = "COOLDOWN"
	AccountNeedsHuman AccountStatus = "NEEDS_HUMAN"
	AccountBanned     AccountStatus = "BANNED"
)

var sourceTransitions = map[SourceStatus][]SourceStatus{
	SourcePending:      {SourceDownloading, SourceFailed},
	SourceDownloading:  {SourceTriaged, SourcePending, SourceFailed, SourceQuarantine},
	SourceTriaged:      {SourceTranscribing, SourceFailed},
	SourceTranscribing: {SourceClipped, SourceTriaged, SourceFailed, SourceQuarantine},
}

var clipTransitions = map[ClipStatus][]ClipStatus{
	ClipPending: {ClipCutting, ClipFailed},
	ClipCutting: {ClipReady, ClipPending, ClipFailed, ClipQuarantine},
}

var variantTransitions = map[VariantStatus][]VariantStatus{
	VariantPending:    {VariantMutating, VariantFailed},
	VariantMutating:   {VariantMutated, VariantPending, VariantFailed, VariantQuarantine},
	VariantMutated:    {VariantRendering, VariantFailed},
	VariantRendering:  {VariantRendered, VariantMutated, VariantFailed, VariantQuarantine},
	VariantRendered:   {VariantValidating, VariantFailed},
	VariantValidating: {VariantReviewBuffer, VariantReady, VariantRendered, VariantFailed, VariantQuarantine},
	VariantReviewBuffer: {
		VariantReady,
		VariantFailed,
	},
}

var publicationTransitions = map[PublicationStatus][]PublicationStatus{
	PubActionRequired: {PubPublished, PubScheduled, PubCancelled},
	PubScheduled:      {PubPublishing, PubExported, PubFailed, PubNeedsHuman, PubSuperseded, PubCancelled},
	PubPublishing:     {PubDraft, PubActionRequired, PubPublished, PubScheduled, PubFailed, PubNeedsHuman, PubQuarantine},
	PubExported:       {PubPublishing, PubPublished, PubSuperseded, PubCancelled},
	PubCancelled:      {PubSuperseded},
	PubPublished:      {PubSuperseded},
	PubFailed:         {PubSuperseded},
	PubNeedsHuman:     {PubScheduled, PubPublished, PubSuperseded},
	PubQuarantine:     {PubScheduled, PubSuperseded},
}

var accountTransitions = map[AccountStatus][]AccountStatus{
	AccountNew:        {AccountWarmingUp, AccountActive, AccountNeedsHuman, AccountBanned},
	AccountWarmingUp:  {AccountActive, AccountCooldown, AccountNeedsHuman, AccountBanned},
	AccountActive:     {AccountCooldown, AccountNeedsHuman, AccountBanned},
	AccountCooldown:   {AccountActive, AccountNeedsHuman, AccountBanned},
	AccountNeedsHuman: {AccountActive, AccountWarmingUp, AccountBanned},
}

func containsStatus[T comparable](allowed map[T][]T, from, to T) bool {
	for _, candidate := range allowed[from] {
		if candidate == to {
			return true
		}
	}
	return false
}

// CanTransitionSource reports whether from -> to is valid for sources.
func CanTransitionSource(from, to SourceStatus) bool {
	return containsStatus(sourceTransitions, from, to)
}

// CanTransitionClip reports whether from -> to is valid for source_clips.
func CanTransitionClip(from, to ClipStatus) bool {
	return containsStatus(clipTransitions, from, to)
}

// CanTransitionVariant reports whether from -> to is valid for variants.
func CanTransitionVariant(from, to VariantStatus) bool {
	return containsStatus(variantTransitions, from, to)
}

// CanTransitionPublication reports whether from -> to is valid for publications.
func CanTransitionPublication(from, to PublicationStatus) bool {
	return containsStatus(publicationTransitions, from, to)
}

// CanTransitionAccount reports whether from -> to is valid for platform_accounts.
func CanTransitionAccount(from, to AccountStatus) bool {
	return containsStatus(accountTransitions, from, to)
}

// CalmSourceCheckpoint returns the safe resting state before an active source state.
func CalmSourceCheckpoint(active SourceStatus) (SourceStatus, bool) {
	switch active {
	case SourceDownloading:
		return SourcePending, true
	case SourceTranscribing:
		return SourceTriaged, true
	default:
		return "", false
	}
}

// CalmClipCheckpoint returns the safe resting state before an active clip state.
func CalmClipCheckpoint(active ClipStatus) (ClipStatus, bool) {
	if active == ClipCutting {
		return ClipPending, true
	}
	return "", false
}

// CalmVariantCheckpoint returns the safe resting state before an active variant state.
func CalmVariantCheckpoint(active VariantStatus) (VariantStatus, bool) {
	switch active {
	case VariantMutating:
		return VariantPending, true
	case VariantRendering:
		return VariantMutated, true
	case VariantValidating:
		return VariantRendered, true
	default:
		return "", false
	}
}

// CalmPublicationCheckpoint returns the safe resting state before an active publication state.
func CalmPublicationCheckpoint(active PublicationStatus) (PublicationStatus, bool) {
	if active == PubPublishing {
		return PubScheduled, true
	}
	return "", false
}

// IsRetryableError reports whether errCode qualifies for exponential backoff retry.
func IsRetryableError(code CoreErrorCode) bool {
	return code == CoreErrTimeout || code == CoreErrTransient
}

// BackoffDuration returns exponential backoff delay: 30s * 2^(retryAttempt-1).
func BackoffDuration(retryAttempt int) time.Duration {
	if retryAttempt <= 1 {
		return 30 * time.Second
	}
	if retryAttempt > 10 {
		retryAttempt = 10
	}
	return 30 * time.Second * time.Duration(1<<(retryAttempt-1))
}
