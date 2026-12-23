package server

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestMaintenanceCommands(t *testing.T) {
	s, store, root := newTestServer(t)
	id := seedVariantWithVideo(t, store, root+"/temp/test.mp4")
	ctx := context.Background()
	brands, err := store.ListBrands(ctx)
	if err != nil || len(brands) != 1 {
		t.Fatal(err)
	}
	if _, err = store.CreateTopic(ctx, brands[0].ID, "GTA 6", nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	if msg := s.command(ctx, "/topics", nil); !strings.Contains(msg, "gta-6") {
		t.Fatal(msg)
	}
	if msg := s.command(ctx, "/generate", []string{"gta-6", "6"}); !strings.Contains(msg, "5") {
		t.Fatal(msg)
	}
	if msg := s.command(ctx, "/status", nil); !strings.Contains(msg, "REVIEW_BUFFER") || !strings.Contains(msg, "GiB") {
		t.Fatal(msg)
	}
	if _, err := store.Writer().Exec("UPDATE variants SET qc_status='PASSED' WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	if msg := s.command(ctx, "/approve", []string{id}); !strings.Contains(msg, "READY") {
		t.Fatal(msg)
	}
	if v, err := store.GetVariantView(ctx, id); err != nil || v.Status != "READY" {
		t.Fatal(v, err)
	}
	if msg := s.command(ctx, "/reject", []string{id}); !strings.Contains(msg, "QUARANTINE") {
		t.Fatal(msg)
	}
	for _, path := range []string{"/api/backup", "/api/cleanup", "/api/maintenance"} {
		method := http.MethodPost
		if path == "/api/maintenance" {
			method = http.MethodGet
		}
		rec := do(t, s.Handler(), method, path, nil, nil)
		if rec.Code != 200 {
			t.Fatal(path, rec.Code, rec.Body.String())
		}
		if method == http.MethodGet && !strings.Contains(rec.Body.String(), "last_backup") {
			t.Fatal(rec.Body.String())
		}
	}
}
