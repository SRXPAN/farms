package events

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/db"
	"farms/internal/models"
)

func TestRedactorMasksLongestAndURLCreds(t *testing.T) {
	r := NewRedactor("tok_short", "tok_short_extended_123", "123")

	input := "proxy=socks5://alice:s3cr3tPass@10.0.0.1:1080 key=tok_short_extended_123 tiny=123"
	got := r.Redact(input)

	for _, forbid := range []string{"alice", "s3cr3tPass", "tok_short_extended_123"} {
		if strings.Contains(got, forbid) {
			t.Errorf("redacted output leaked %q: %s", forbid, got)
		}
	}
	if !strings.Contains(got, "socks5://[REDACTED]:[REDACTED]@10.0.0.1:1080") {
		t.Errorf("URL credentials not masked cleanly: %s", got)
	}
	if !strings.Contains(got, "tiny=123") {
		t.Errorf("short <4 char value should not be masked: %s", got)
	}
	if !r.ContainsSecret("http://u:p@host:80") || !r.ContainsSecret("val tok_short ok") {
		t.Errorf("expected ContainsSecret to match URL creds and secret")
	}
	if r.ContainsSecret("normal text 123") {
		t.Errorf("unexpected secret match in benign text")
	}
}

func TestRotatingLoggerRedactsAndRotates(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "factory.log")
	r := NewRedactor("sk-super-secret-token")

	var mem bytes.Buffer
	l, closer, err := newRotatingLogger(logPath, 150, r, &mem)
	if err != nil {
		t.Fatalf("newRotatingLogger: %v", err)
	}
	defer func() { _ = closer.Close() }()

	scoped := WithContextFields(l, "src_1", "brand_01")
	for i := 0; i < 6; i++ {
		scoped.Info("failed with sk-super-secret-token", "proxy", "socks5://bob:pw99@1.2.3.4:1080")
	}
	_ = closer.Close()

	if _, err := os.Stat(logPath + ".1"); err != nil {
		t.Fatalf("expected rotated file %s.1 to exist: %v", logPath, err)
	}

	for _, data := range []string{mem.String()} {
		if strings.Contains(data, "sk-super-secret-token") || strings.Contains(data, "pw99") {
			t.Fatalf("secret leaked to log output: %s", data)
		}
		if !strings.Contains(data, "job_id=src_1") || !strings.Contains(data, "brand_id=brand_01") {
			t.Errorf("missing context fields in log: %s", data)
		}
	}
}

func TestBusThrottlingAndPruneTTL(t *testing.T) {
	dir := t.TempDir()
	store, err := db.Open(filepath.Join(dir, "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()

	ctx := context.Background()
	if err := store.MigrateDir(ctx, filepath.Join("..", "..", "migrations")); err != nil {
		t.Fatal(err)
	}

	r := NewRedactor("secret_tok_999")
	bus := NewBus(store, r)

	var subCount int
	unsub := bus.Subscribe(func(_ models.PipelineEvent) { subCount++ })
	defer unsub()

	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	brand := "brand_01"
	emit := func(pct float64, st models.NodeStatus, label string, ts time.Time) {
		if err := bus.Publish(ctx, models.PipelineEvent{
			JobID:       "src_1",
			ItemID:      "var_1",
			EntityType:  models.EntityVariant,
			EntityID:    "var_1",
			Stage:       models.StageRenderer,
			BrandID:     &brand,
			Status:      st,
			ProgressPct: pct,
			StepLabel:   label,
			Timestamp:   ts,
		}); err != nil {
			t.Fatalf("Publish(%v): %v", pct, err)
		}
	}

	emit(0, models.NodeRunning, "start secret_tok_999", now) // persisted (first)
	emit(2, models.NodeRunning, "minor progress", now)       // throttled (<5%)
	emit(4, models.NodeRunning, "minor progress 2", now)     // throttled (<5% from 0)
	emit(5, models.NodeRunning, "quarter step", now)         // persisted (>=5%)
	emit(100, models.NodeDone, "finished", now)              // persisted (terminal)

	if subCount != 5 {
		t.Errorf("subscribers should receive all 5 events, got %d", subCount)
	}

	var persisted int
	var firstLabel string
	if err := store.Reader().QueryRowContext(ctx, "SELECT COUNT(*) FROM pipeline_events").Scan(&persisted); err != nil {
		t.Fatal(err)
	}
	if persisted != 3 {
		t.Fatalf("expected 3 persisted events after throttling, got %d", persisted)
	}
	if err := store.Reader().QueryRowContext(ctx, "SELECT step_label FROM pipeline_events ORDER BY id LIMIT 1").Scan(&firstLabel); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(firstLabel, "secret_tok_999") {
		t.Fatalf("step_label leaked secret into DB: %s", firstLabel)
	}

	// Insert an old 20-day event and verify 14-day TTL prunes only it.
	emit(10, models.NodeRunning, "old event", now.Add(-20*24*time.Hour))
	pruned, err := bus.PruneOldEvents(ctx, now, 14*24*time.Hour)
	if err != nil {
		t.Fatalf("PruneOldEvents: %v", err)
	}
	if pruned != 1 {
		t.Fatalf("expected 1 pruned event, got %d", pruned)
	}
}
