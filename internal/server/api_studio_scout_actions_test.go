package server

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/db"
)

func TestClearRejectedShotsAndStocksKey(t *testing.T) {
	s, _, topic, _ := workbench(t)
	h := s.Handler()
	ctx := context.Background()
	now := time.Now().UTC()

	root := s.opts.Root
	vidClean := filepath.Join(root, "temp", "clean.mp4")
	vidBad := filepath.Join(root, "temp", "bad.mp4")
	_ = os.MkdirAll(filepath.Dir(vidClean), 0o755)
	_ = os.WriteFile(vidClean, []byte("ftypisom"), 0o644)
	_ = os.WriteFile(vidBad, []byte("ftypisom"), 0o644)

	cleanShot, err := s.opts.Store.InsertUploadedTopicShot(ctx, db.TopicShot{
		TopicID: topic.ID, SourceURL: "https://pexels.com/1", FilePath: vidClean, ThumbPath: filepath.Join(root, "temp", "clean.jpg"),
		DurationMs: 3200,
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.opts.Store.MarkTopicShot(ctx, cleanShot.ID, true); err != nil {
		t.Fatal(err)
	}
	badShot, err := s.opts.Store.InsertUploadedTopicShot(ctx, db.TopicShot{
		TopicID: topic.ID, SourceURL: "https://pexels.com/2", FilePath: vidBad, ThumbPath: filepath.Join(root, "temp", "bad.jpg"),
		DurationMs: 3100,
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.opts.Store.MarkTopicShot(ctx, badShot.ID, false); err != nil {
		t.Fatal(err)
	}

	rec := do(t, h, "POST", "/api/topics/"+topic.ID+"/shots/clear-rejected", map[string]any{}, nil)
	if rec.Code != 200 {
		t.Fatalf("clear-rejected: code=%d body=%s", rec.Code, rec.Body.String())
	}
	var clearResp struct {
		Deleted int `json:"deleted"`
		Skipped int `json:"skipped"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &clearResp); err != nil || clearResp.Deleted != 1 || clearResp.Skipped != 0 {
		t.Fatalf("unexpected clearResp: %+v err=%v", clearResp, err)
	}
	remaining, err := s.opts.Store.ListTopicShots(ctx, topic.ID)
	if err != nil || len(remaining) != 1 || remaining[0].ID != cleanShot.ID {
		t.Fatalf("remaining shots = %+v err=%v", remaining, err)
	}

	secret := "pxl_demo_secret_token_value"
	recKey := do(t, h, "POST", "/api/studio/stocks/key", map[string]string{"provider": "pexels", "key": secret}, nil)
	if recKey.Code != 200 {
		t.Fatalf("stocks key save: code=%d body=%s", recKey.Code, recKey.Body.String())
	}
	if strings.Contains(recKey.Body.String(), secret) {
		t.Fatal("secret leaked in HTTP response")
	}
	envBytes, err := os.ReadFile(s.opts.EnvPath)
	if err != nil || !strings.Contains(string(envBytes), "PEXELS_API_KEY="+secret) {
		t.Fatalf("expected PEXELS_API_KEY in .env, err=%v", err)
	}

	badRec := do(t, h, "POST", "/api/studio/stocks/key", map[string]string{"provider": "unknown", "key": "abcdef"}, nil)
	if badRec.Code != 400 {
		t.Fatalf("expected 400 for invalid provider, got %d", badRec.Code)
	}
}
