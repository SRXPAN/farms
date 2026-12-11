package pipeline

import (
	"context"
	"strings"
	"testing"

	"farms/internal/config"
)

// A long pass can run out of space after the initial check. Never claim the next donor.
func TestLowSpaceBeforeClaim(t *testing.T) {
	root := setupTestPipelineRoot(t)
	s := openRegressStore(t, root)
	ctx := context.Background()
	src, _, err := s.AddOrGetSource(ctx, "https://youtu.be/dQw4w9WgXcQ", regressNow)
	if err != nil {
		t.Fatal(err)
	}
	warned := false
	eng := Engine{Store: s, Root: root, Config: config.Config{DiskMinFreeGB: 1000000000},
		alert: func(_ context.Context, key, msg string) { warned = key == "disk" }}
	err = eng.processPendingSources(ctx, "test", &RunSummary{})
	if err == nil || !strings.Contains(err.Error(), "Disk Guard") || !warned {
		t.Fatalf("expected disk guard alert: %v", err)
	}
	after, err := s.GetSource(ctx, src.ID)
	if err != nil || after.Status != "PENDING" || after.RetryCount != 0 {
		t.Fatal(after, err)
	}
}
