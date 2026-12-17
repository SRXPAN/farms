package scheduler

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/monetize"
	"farms/internal/pipeline"
	"farms/migrations"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func openTestStore(t *testing.T, withConfig bool) (string, *db.Store) {
	t.Helper()
	root := t.TempDir()
	if withConfig {
		for _, sub := range []string{"prompts", "sanity", "blacklist"} {
			if err := os.CopyFS(filepath.Join(root, "config", sub), os.DirFS(filepath.Join("..", "..", "config", sub))); err != nil {
				t.Fatal(err)
			}
		}
	}
	s, err := db.Open(filepath.Join(root, "data", "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if err := s.MigrateFS(context.Background(), migrations.FS); err != nil {
		t.Fatal(err)
	}
	return root, s
}

func TestDisabledAndContention(t *testing.T) {
	for _, key := range []string{"AUTOPILOT_ENABLED", "AUTOPILOT_TICK_SEC", "SHADOWBAN_MIN_VIEWS"} {
		t.Setenv(key, "")
	}
	g, err := (config.Config{}).Growth()
	if err != nil || g.Enabled || g.MinViews != 50 || g.Tick != 5*time.Minute {
		t.Fatal(g, err)
	}
	root, s := openTestStore(t, false)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	o := pipeline.PassOptions{Store: s, Root: root, LockPath: filepath.Join(root, "data", "factory.lock")}
	l := New(o, g, nil)
	lock, e := db.AcquireDaemonLock(o.LockPath)
	if e != nil {
		t.Fatal(e)
	}
	l.cycle(ctx)
	lock.Release()
	done := make(chan struct{})
	go func() { defer close(done); l.Run(ctx) }()
	l.Set(true)
	l.Set(false)
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("did not stop")
	}
}

func TestRunReplicationSkipsFastWhenUnconfigured(t *testing.T) {
	ctx := context.Background()
	l := New(pipeline.PassOptions{}, config.Growth{}, nil)
	if err := l.runReplication(ctx); err != nil {
		t.Fatalf("expected nil with empty store/root, got %v", err)
	}
	root, s := openTestStore(t, false)
	l.Options = pipeline.PassOptions{Store: s, Root: root}
	if err := l.runReplication(ctx); err != nil {
		t.Fatalf("expected nil with zero rules, got %v", err)
	}
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	b1, _ := s.CreateBrand(ctx, db.Brand{Name: "B1", Slug: "b1", Niche: "tech", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC"}, now)
	b2, _ := s.CreateBrand(ctx, db.Brand{Name: "B2", Slug: "b2", Niche: "tech", Language: "es-ES", MarketCountry: "ES", TargetTimezone: "UTC"}, now)
	if _, err := s.UpsertReplicationRule(ctx, db.ReplicationRule{SourceBrandID: b1.ID, TargetBrandID: b2.ID, MinViews24h: 100, Enabled: false}, now); err != nil {
		t.Fatal(err)
	}
	if err := l.runReplication(ctx); err != nil {
		t.Fatalf("expected fast-skip when only disabled rules exist, got %v", err)
	}
}

func TestCycleErrorIsolationAndReplication(t *testing.T) {
	ctx := context.Background()
	root, s := openTestStore(t, true)
	now := time.Now().UTC()
	b1, _ := s.CreateBrand(ctx, db.Brand{Name: "EN", Slug: "en", Niche: "tech", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC"}, now)
	b2, _ := s.CreateBrand(ctx, db.Brand{Name: "ES", Slug: "es", Niche: "tech", Language: "es-ES", MarketCountry: "ES", TargetTimezone: "UTC"}, now)
	_, _ = s.UpsertReplicationRule(ctx, db.ReplicationRule{SourceBrandID: b1.ID, TargetBrandID: b2.ID, MinViews24h: 1000, Enabled: true}, now)
	accYT, _ := s.CreateAccount(ctx, db.PlatformAccount{BrandID: b1.ID, Platform: "youtube", Handle: "@en"}, now)
	accIG, _ := s.CreateAccount(ctx, db.PlatformAccount{
		BrandID: b1.ID, Platform: "instagram", Handle: "@en_ig", ExecutionMode: "official_api",
		AccountStatus: "ACTIVE", MaxPostsPerDay: 1, PostingWindowStart: "00:00", PostingWindowEnd: "23:59",
	}, now)
	topic, _ := s.CreateTopic(ctx, b1.ID, "ai workflow", []string{"2026"}, now)
	shotDir := filepath.Join(root, "shots", topic.ID)
	_ = os.MkdirAll(shotDir, 0o755)
	var toIns []db.TopicShot
	for i := 0; i < 6; i++ {
		fp := filepath.Join(shotDir, "s"+string(rune('a'+i))+".mp4")
		_ = os.WriteFile(fp, []byte("mp4"), 0o644)
		toIns = append(toIns, db.TopicShot{SourceURL: "https://youtu.be/abc", SourceTitle: "Hit", FilePath: fp, ThumbPath: fp + ".jpg", DurationMs: 3000})
	}
	shots, _ := s.InsertTopicShots(ctx, topic.ID, toIns, now)
	var verdicts []db.ShotVerdict
	var shotIDs []string
	var scenes []map[string]any
	for i, sh := range shots {
		verdicts = append(verdicts, db.ShotVerdict{ShotID: sh.ID, Tags: []string{"tech"}, IsClean: true})
		shotIDs = append(shotIDs, sh.ID)
		scenes = append(scenes, map[string]any{"narration": "This creator workflow automates daily tasks fast.", "shot": i + 1, "mood": "tense"})
	}
	_ = s.ApplyShotVerdicts(ctx, verdicts)
	rawSB, _ := json.Marshal(map[string]any{
		"angle_title": "Fast flow", "hook_summary": "Hook", "hook_text": "Watch this workflow.",
		"caption_text": "Full system walkthrough.", "hashtags": []string{"#ai"}, "scenes": scenes, "shot_ids": shotIDs, "topic_id": topic.ID,
	})
	vHit, _ := s.CreateStoryboard(ctx, topic, db.Storyboard{
		VoiceID: "en-US-AndrewNeural", Script: string(rawSB), Preset: monetize.Short40, AngleTitle: "Fast flow", HookSummary: "Hook", ShotIDs: shotIDs,
	}, now)
	pubHit, _, _ := s.CreateOrGetPublication(ctx, db.Publication{VariantID: vHit.ID, AccountID: accYT.ID, Platform: "youtube", ScheduledAt: db.FormatTime(now.Add(-48 * time.Hour))}, now)
	_, _ = s.Writer().Exec(`UPDATE publications SET status='PUBLISHED', studio_visibility='public', published_at=? WHERE id=?`, db.FormatTime(now.Add(-30*time.Hour)), pubHit.ID)
	views := int64(5000)
	_ = s.SaveMetric(ctx, pubHit.ID, db.Metric{Views: &views}, nil, now)
	_, _, _ = s.CreateOrGetPublication(ctx, db.Publication{VariantID: vHit.ID, AccountID: accIG.ID, Platform: "instagram", ScheduledAt: db.FormatTime(now.Add(-time.Minute))}, now)
	_, _ = s.AddBrandFeed(ctx, b1.ID, "hackernews", "ai", "", 15, now)
	var llmCalls atomic.Int32
	origRT := http.DefaultTransport
	http.DefaultTransport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if strings.Contains(r.URL.Host, "hacker-news") {
			return &http.Response{StatusCode: http.StatusInternalServerError, Body: io.NopCloser(strings.NewReader("feed down"))}, nil
		}
		llmCalls.Add(1)
		var esScenes []map[string]any
		for i := 0; i < 6; i++ {
			esScenes = append(esScenes, map[string]any{"narration": "Este flujo de trabajo automatiza cada paso hoy.", "shot": i + 1, "mood": "tense"})
		}
		reply, _ := json.Marshal(map[string]any{
			"angle_title": "Flujo rapido", "hook_summary": "Gancho", "hook_text": "Mira este flujo.",
			"caption_text": "Sistema completo.", "hashtags": []string{"#ia"}, "scenes": esScenes,
		})
		payload, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": string(reply)}}}})
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(string(payload)))}, nil
	})
	t.Cleanup(func() { http.DefaultTransport = origRT })
	var warns []string
	cfg := config.Config{DiskMinFreeGB: 1, LLMProvider: "openai", LLMBaseURL: "https://api.example.com/v1", LLMAPIKey: "sk-test-offline", LLMModel: "gpt-4o-mini"}
	l := New(pipeline.PassOptions{Store: s, Root: root, LockPath: filepath.Join(root, "data", "factory.lock"), Config: cfg}, config.Growth{Tick: time.Minute}, func(msg string) {
		warns = append(warns, msg)
	})
	l.cycle(ctx)
	if llmCalls.Load() != 1 {
		t.Fatalf("expected 1 LLM call, got %d (warns=%v)", llmCalls.Load(), warns)
	}
	if rep, err := s.GetReplicationBySourceAndTarget(ctx, pubHit.ID, b2.ID); err != nil || rep.Status != "CREATED" {
		t.Fatalf("expected CREATED replication despite publish/feeds errors, got %+v err=%v", rep, err)
	}
	if joined := strings.Join(warns, " | "); !strings.Contains(joined, "Autopilot · publish") || !strings.Contains(joined, "Feeds · часткові помилки") {
		t.Fatalf("expected isolated publish and feeds warnings, got %q", joined)
	}
}
