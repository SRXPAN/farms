package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestVariantPassportEndpointLiveAndOutbox(t *testing.T) {
	srv, _, topic, _ := workbench(t)
	store := srv.opts.Store
	root := srv.opts.Root

	v, err := store.CreateTopicVideo(context.Background(), topic, "", `{"topic_id":"`+topic.ID+`"}`, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	vidDir := filepath.Join(root, "temp", v.ID)
	if err := os.MkdirAll(vidDir, 0o755); err != nil {
		t.Fatal(err)
	}
	vidPath := filepath.Join(vidDir, "video.mp4")
	if err := os.WriteFile(vidPath, []byte("mp4"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(vidDir, "subs.srt"), []byte("1\n00:00:00,000 --> 00:00:01,000\nhi\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	manifest := `{"script_model":"test-llm","voice":"en_US-lessac-medium","tts_engine":"piper","encoder":"libx264","cuts":[]}`
	if _, err := store.Writer().Exec(`UPDATE variants SET video_path=?, render_manifest=?, status='READY', qc_status='PASSED' WHERE id=?`, vidPath, manifest, v.ID); err != nil {
		t.Fatal(err)
	}

	// Live passport fallback before passport.json exists.
	req := httptest.NewRequest(http.MethodGet, "/api/variants/"+v.ID+"/passport", nil)
	req.Host = "127.0.0.1:8080"
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["available"] != true || got["source"] != "live" || got["has_srt"] != true {
		t.Fatalf("unexpected live response: %+v", got)
	}

	// Ready passport.json on disk is preferred and served directly.
	outPassport := `{"variant_id":"` + v.ID + `","script_model":"saved-model","fact_sources":["https://example.com/news"]}`
	if err := os.WriteFile(filepath.Join(vidDir, "passport.json"), []byte(outPassport), 0o600); err != nil {
		t.Fatal(err)
	}
	req2 := httptest.NewRequest(http.MethodGet, "/api/variants/"+v.ID+"/passport", nil)
	req2.Host = "127.0.0.1:8080"
	rec2 := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK || !strings.Contains(rec2.Body.String(), `"source":"outbox"`) || !strings.Contains(rec2.Body.String(), `"saved-model"`) {
		t.Fatalf("expected outbox passport, got %d %s", rec2.Code, rec2.Body.String())
	}
}
