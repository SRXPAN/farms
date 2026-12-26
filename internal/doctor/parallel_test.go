package doctor

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func TestRunGroupsPreservesOrderAndParallelizes(t *testing.T) {
	tasks := make([]func() []Check, 5)
	for i := range tasks {
		i := i
		tasks[i] = func() []Check {
			time.Sleep(100 * time.Millisecond)
			return []Check{{Name: fmt.Sprintf("probe-%d", i), Status: StatusOK}}
		}
	}
	start := time.Now()
	got := runGroups(5, tasks)
	elapsed := time.Since(start)
	if len(got) != 5 {
		t.Fatalf("expected 5 checks, got %d", len(got))
	}
	for i, c := range got {
		want := fmt.Sprintf("probe-%d", i)
		if c.Name != want {
			t.Fatalf("index %d: got %q, want %q", i, c.Name, want)
		}
	}
	if elapsed >= 350*time.Millisecond {
		t.Fatalf("expected parallel execution < 350ms, took %v", elapsed)
	}
}

func TestDoctorRunDeterministicOrder(t *testing.T) {
	now := time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	root := t.TempDir()
	envPath := writeValidEnv(t, nil)
	deps := healthyDeps(now)
	deps.ProbeBrowser = func(_ context.Context) (string, error) {
		time.Sleep(25 * time.Millisecond)
		return "ok", nil
	}
	first := Run(context.Background(), deps, root, envPath)
	second := Run(context.Background(), deps, root, envPath)
	if len(first) != len(second) {
		t.Fatalf("length mismatch: %d vs %d", len(first), len(second))
	}
	for i := range first {
		if first[i].Name != second[i].Name {
			t.Fatalf("order mismatch at %d: %q vs %q", i, first[i].Name, second[i].Name)
		}
	}
}
