package events

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"sync"
	"time"

	"farms/internal/db"
	"farms/internal/models"
)

const (
	defaultProgressStep = 5.0
	defaultEventTTL     = 14 * 24 * time.Hour
)

type throttleKey struct {
	jobID    string
	stage    models.Stage
	itemID   string
	entityID string
}

type throttleState struct {
	status      models.NodeStatus
	progressPct float64
}

// Bus broadcasts redacted PipelineEvents to live subscribers and persists throttled
// snapshots to SQLite pipeline_events.
type Bus struct {
	store    *db.Store
	redactor *Redactor

	subMu  sync.RWMutex
	nextID int
	subs   map[int]func(models.PipelineEvent)

	thMu     sync.Mutex
	throttle map[throttleKey]throttleState
}

// NewBus creates an EventBus; store may be nil for in-memory testing.
func NewBus(store *db.Store, redactor *Redactor) *Bus {
	if redactor == nil {
		redactor = NewRedactor()
	}
	return &Bus{
		store:    store,
		redactor: redactor,
		subs:     make(map[int]func(models.PipelineEvent)),
		throttle: make(map[throttleKey]throttleState),
	}
}

// Subscribe registers a synchronous listener and returns an unsubscribe function.
func (b *Bus) Subscribe(fn func(models.PipelineEvent)) func() {
	b.subMu.Lock()
	b.nextID++
	id := b.nextID
	b.subs[id] = fn
	b.subMu.Unlock()

	return func() {
		b.subMu.Lock()
		delete(b.subs, id)
		b.subMu.Unlock()
	}
}

// Publish normalizes and redacts ev, notifies subscribers, and persists throttled rows to SQLite.
func (b *Bus) Publish(ctx context.Context, ev models.PipelineEvent) error {
	ev.Type = "event"
	if ev.Timestamp.IsZero() {
		ev.Timestamp = time.Now().UTC()
	}
	ev.StepLabel = b.redactor.Redact(ev.StepLabel)

	b.subMu.RLock()
	listeners := make([]func(models.PipelineEvent), 0, len(b.subs))
	for _, fn := range b.subs {
		listeners = append(listeners, fn)
	}
	b.subMu.RUnlock()

	for _, fn := range listeners {
		fn(ev)
	}

	if b.store == nil {
		return nil
	}
	if !b.shouldPersist(ev) {
		return nil
	}

	var brandVal any
	if ev.BrandID != nil {
		brandVal = *ev.BrandID
	}
	var artifactVal any
	if ev.ArtifactPath != nil {
		artifactVal = *ev.ArtifactPath
	}

	return b.store.WithWriteTx(ctx, func(conn *sql.Conn) error {
		const q = `
INSERT INTO pipeline_events(
    job_id, node_id, item_id, entity_type, entity_id, stage, brand_id,
    status, progress_pct, step_label, artifact_path, created_at
) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
		_, err := conn.ExecContext(
			ctx,
			q,
			ev.JobID,
			ev.NodeID,
			ev.ItemID,
			string(ev.EntityType),
			ev.EntityID,
			string(ev.Stage),
			brandVal,
			string(ev.Status),
			ev.ProgressPct,
			ev.StepLabel,
			artifactVal,
			db.FormatTime(ev.Timestamp),
		)
		if err != nil {
			return fmt.Errorf("запис pipeline_event: %w", err)
		}
		return nil
	})
}

func (b *Bus) shouldPersist(ev models.PipelineEvent) bool {
	key := throttleKey{
		jobID:    ev.JobID,
		stage:    ev.Stage,
		itemID:   ev.ItemID,
		entityID: ev.EntityID,
	}

	b.thMu.Lock()
	defer b.thMu.Unlock()

	prev, exists := b.throttle[key]
	hasArtifact := ev.ArtifactPath != nil && *ev.ArtifactPath != ""
	persist := !exists ||
		prev.status != ev.Status ||
		math.Abs(ev.ProgressPct-prev.progressPct) >= defaultProgressStep ||
		hasArtifact

	if ev.Status == models.NodeDone || ev.Status == models.NodeFailed || ev.Status == models.NodeNeedsHuman {
		delete(b.throttle, key)
		return true
	}
	if persist {
		b.throttle[key] = throttleState{
			status:      ev.Status,
			progressPct: ev.ProgressPct,
		}
	}
	return persist
}

// PruneOldEvents removes pipeline_events rows older than retention (defaults to 14 days).
func (b *Bus) PruneOldEvents(ctx context.Context, now time.Time, retention time.Duration) (int64, error) {
	if b.store == nil {
		return 0, nil
	}
	if retention <= 0 {
		retention = defaultEventTTL
	}
	cutoff := db.FormatTime(now.Add(-retention))
	var deleted int64
	err := b.store.WithWriteTx(ctx, func(conn *sql.Conn) error {
		res, err := conn.ExecContext(ctx, "DELETE FROM pipeline_events WHERE created_at < ?", cutoff)
		if err != nil {
			return fmt.Errorf("очищення старих pipeline_events: %w", err)
		}
		deleted, _ = res.RowsAffected()
		return nil
	})
	return deleted, err
}
