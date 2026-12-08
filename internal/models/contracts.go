// Package models defines shared domain types, enums, and JSON IPC contracts
// used between the Go orchestrator and external adapters.
package models

import "time"

// Stage identifies a pipeline stage in the Frankenstein adapter architecture.
type Stage string

const (
	StageIngestion Stage = "ingestion"
	StageMutator   Stage = "mutator"
	StageRenderer  Stage = "renderer"
	StagePublisher Stage = "publisher"
	StageAnalytics Stage = "analytics"
)

// AllStages lists every valid pipeline stage matching contracts/*.schema.json.
var AllStages = []Stage{
	StageIngestion,
	StageMutator,
	StageRenderer,
	StagePublisher,
	StageAnalytics,
}

// Runtime identifies how an adapter subprocess is executed.
type Runtime string

const (
	RuntimeBinary   Runtime = "binary"
	RuntimeUVPython Runtime = "uv-python"
	RuntimeNode     Runtime = "node"
)

// AllRuntimes lists every valid adapter runtime matching adapter_manifest.schema.json.
var AllRuntimes = []Runtime{
	RuntimeBinary,
	RuntimeUVPython,
	RuntimeNode,
}

// NodeStatus represents the execution state of a pipeline node in PipelineEvent.
type NodeStatus string

const (
	NodeIdle       NodeStatus = "IDLE"
	NodeRunning    NodeStatus = "RUNNING"
	NodeDone       NodeStatus = "DONE"
	NodeNeedsHuman NodeStatus = "NEEDS_HUMAN"
	NodeFailed     NodeStatus = "FAILED"
)

// AllNodeStatuses lists every valid node status matching pipeline_event.schema.json.
var AllNodeStatuses = []NodeStatus{
	NodeIdle,
	NodeRunning,
	NodeDone,
	NodeNeedsHuman,
	NodeFailed,
}

// EntityType identifies the database entity referenced by a PipelineEvent.
type EntityType string

const (
	EntitySource      EntityType = "source"
	EntityClip        EntityType = "clip"
	EntityVariant     EntityType = "variant"
	EntityPublication EntityType = "publication"
)

// AllEntityTypes lists every valid entity type matching pipeline_event.schema.json.
var AllEntityTypes = []EntityType{
	EntitySource,
	EntityClip,
	EntityVariant,
	EntityPublication,
}

// AdapterErrorCode defines standardized wire failure codes returned by adapters.
type AdapterErrorCode string

// ErrorCode is an alias for AdapterErrorCode kept for backward compatibility.
type ErrorCode = AdapterErrorCode

const (
	ErrInvalidMedia      AdapterErrorCode = "INVALID_MEDIA"
	ErrNeedsHuman        AdapterErrorCode = "NEEDS_HUMAN"
	ErrProxyDown         AdapterErrorCode = "PROXY_DOWN"
	ErrExtractorOutdated AdapterErrorCode = "EXTRACTOR_OUTDATED"
	ErrTransient         AdapterErrorCode = "TRANSIENT_ERROR"
)

// AllAdapterErrorCodes lists every valid adapter error code matching adapter_result.schema.json.
var AllAdapterErrorCodes = []AdapterErrorCode{
	ErrInvalidMedia,
	ErrNeedsHuman,
	ErrProxyDown,
	ErrExtractorOutdated,
	ErrTransient,
}

// AllErrorCodes aliases AllAdapterErrorCodes.
var AllErrorCodes = AllAdapterErrorCodes

// CoreErrorCode defines the database superset of adapter and core-orchestrator error codes.
type CoreErrorCode string

const (
	CoreErrInvalidMedia      CoreErrorCode = CoreErrorCode(ErrInvalidMedia)
	CoreErrNeedsHuman        CoreErrorCode = CoreErrorCode(ErrNeedsHuman)
	CoreErrProxyDown         CoreErrorCode = CoreErrorCode(ErrProxyDown)
	CoreErrExtractorOutdated CoreErrorCode = CoreErrorCode(ErrExtractorOutdated)
	CoreErrTransient         CoreErrorCode = CoreErrorCode(ErrTransient)
	CoreErrTimeout           CoreErrorCode = "TIMEOUT"
	CoreErrContentRejected   CoreErrorCode = "CONTENT_REJECTED"
	CoreErrUnsupportedSource CoreErrorCode = "UNSUPPORTED_SOURCE"
	CoreErrVerifyIfPublished CoreErrorCode = "VERIFY_IF_PUBLISHED"
)

// AllCoreErrorCodes lists every valid core error code stored in factory.db.
var AllCoreErrorCodes = []CoreErrorCode{
	CoreErrInvalidMedia,
	CoreErrNeedsHuman,
	CoreErrProxyDown,
	CoreErrExtractorOutdated,
	CoreErrTransient,
	CoreErrTimeout,
	CoreErrContentRejected,
	CoreErrUnsupportedSource,
	CoreErrVerifyIfPublished,
}

// AdapterManifest mirrors contracts/adapter_manifest.schema.json.
type AdapterManifest struct {
	Name           string   `json:"name"`
	Stage          Stage    `json:"stage"`
	Runtime        Runtime  `json:"runtime"`
	GPURequired    bool     `json:"gpu_required"`
	EntryCommand   []string `json:"entry_command"`
	SchemaVersion  string   `json:"schema_version"`
	MinToolVersion string   `json:"min_tool_version"`
	TimeoutSec     int      `json:"timeout_sec"`
	IdleTimeoutSec int      `json:"idle_timeout_sec"`
	SupportsBatch  bool     `json:"supports_batch"`
}

// AdapterRequestItem represents one item in a batched adapter call.
type AdapterRequestItem struct {
	ItemID  string         `json:"item_id"`
	Payload map[string]any `json:"payload"`
}

// AdapterRequest mirrors contracts/adapter_request.schema.json.
type AdapterRequest struct {
	JobID         string               `json:"job_id"`
	Stage         Stage                `json:"stage"`
	SchemaVersion string               `json:"schema_version"`
	Workdir       string               `json:"workdir"`
	BrandID       *string              `json:"brand_id,omitempty"`
	Payload       map[string]any       `json:"payload"`
	Items         []AdapterRequestItem `json:"items,omitempty"`
	DryRun        bool                 `json:"dry_run"`
}

// PipelineEvent mirrors contracts/pipeline_event.schema.json.
type PipelineEvent struct {
	Type         string     `json:"type"`
	JobID        string     `json:"job_id"`
	NodeID       string     `json:"node_id,omitempty"`
	ItemID       string     `json:"item_id,omitempty"`
	EntityType   EntityType `json:"entity_type,omitempty"`
	EntityID     string     `json:"entity_id,omitempty"`
	Stage        Stage      `json:"stage"`
	BrandID      *string    `json:"brand_id,omitempty"`
	Status       NodeStatus `json:"status"`
	ProgressPct  float64    `json:"progress_pct"`
	StepLabel    string     `json:"step_label"`
	ArtifactPath *string    `json:"artifact_path,omitempty"`
	Timestamp    time.Time  `json:"timestamp"`
}

// AdapterItemResult represents one item's outcome in a batched adapter response.
type AdapterItemResult struct {
	ItemID      string           `json:"item_id"`
	OK          bool             `json:"ok"`
	Data        map[string]any   `json:"data,omitempty"`
	ErrorCode   AdapterErrorCode `json:"error_code,omitempty"`
	ErrorReason string           `json:"error_reason,omitempty"`
}

// AdapterResult mirrors contracts/adapter_result.schema.json.
type AdapterResult struct {
	Type        string              `json:"type"`
	OK          bool                `json:"ok"`
	Data        map[string]any      `json:"data,omitempty"`
	Items       []AdapterItemResult `json:"items,omitempty"`
	ErrorCode   AdapterErrorCode    `json:"error_code,omitempty"`
	ErrorReason string              `json:"error_reason,omitempty"`
}
