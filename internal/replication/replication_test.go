package replication

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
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
	"farms/internal/llm"
	"farms/internal/monetize"
	"farms/internal/sanity"
	"farms/migrations"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func mustOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func setupTestEnv(t *testing.T) (string, *db.Store, *sanity.Gate, time.Time) {
	t.Helper()
	root := t.TempDir()
	// Symlink or copy config dir? LoadPrompt & LoadDir read from Root/config. Copy prompts+sanity+blacklist.
	repoConfig := filepath.Join("..", "..", "config")
	for _, sub := range []string{"prompts", "sanity", "blacklist"} {
		srcDir := filepath.Join(repoConfig, sub)
		dstDir := filepath.Join(root, "config", sub)
		mustOK(t, os.MkdirAll(dstDir, 0o755))
		entries, err := os.ReadDir(srcDir)
		mustOK(t, err)
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			b, rErr := os.ReadFile(filepath.Join(srcDir, e.Name()))
			mustOK(t, rErr)
			mustOK(t, os.WriteFile(filepath.Join(dstDir, e.Name()), b, 0o644))
		}
	}
	store, err := db.Open(filepath.Join(root, "factory.db"))
	mustOK(t, err)
	t.Cleanup(func() { _ = store.Close() })
	mustOK(t, store.MigrateFS(context.Background(), migrations.FS))
	gate, err := sanity.LoadDir(filepath.Join(root, "config"))
	mustOK(t, err)
	return root, store, gate, time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
}

func seedSourceHit(t *testing.T, ctx context.Context, store *db.Store, root string, srcBrand, accID, query, angle string, views int64, pubAt time.Time) (db.Topic, []db.TopicShot, db.Publication) {
	t.Helper()
	topic, err := store.CreateTopic(ctx, srcBrand, query, []string{"2026"}, pubAt)
	if err != nil {
		t.Fatal(err)
	}
	shotDir := filepath.Join(root, "shots", topic.ID)
	if err := os.MkdirAll(shotDir, 0o755); err != nil {
		t.Fatal(err)
	}
	toIns := make([]db.TopicShot, 6)
	for i := range toIns {
		fp := filepath.Join(shotDir, "shot_"+string(rune('a'+i))+".mp4")
		if err := os.WriteFile(fp, []byte("mp4-data"), 0o644); err != nil {
			t.Fatal(err)
		}
		dh := sha256.Sum256([]byte(fmt.Sprintf("d:%s:%d", query, i)))
		ph := sha256.Sum256([]byte(fmt.Sprintf("p:%s:%d", query, i)))
		toIns[i] = db.TopicShot{
			SourceURL: "https://youtu.be/src123", SourceTitle: "Viral Clip", FilePath: fp,
			ThumbPath: fp + ".jpg", DurationMs: 3000, Author: "Ann Lee", License: "Pexels License",
			DHash: hex.EncodeToString(dh[:8]), PHash: hex.EncodeToString(ph[:8]),
		}
	}
	shots, err := store.InsertTopicShots(ctx, topic.ID, toIns, pubAt)
	if err != nil || len(shots) != 6 {
		t.Fatalf("InsertTopicShots: len=%d err=%v", len(shots), err)
	}
	verdicts := make([]db.ShotVerdict, len(shots))
	shotIDs := make([]string, len(shots))
	scenes := make([]storyScene, len(shots))
	for i, sh := range shots {
		verdicts[i] = db.ShotVerdict{ShotID: sh.ID, Tags: []string{"city", "night"}, IsClean: true}
		shotIDs[i] = sh.ID
		scenes[i] = storyScene{Narration: "This is the fastest workflow for the modern creator team.", Shot: i + 1, Mood: "tense"}
	}
	if err := store.ApplyShotVerdicts(ctx, verdicts); err != nil {
		t.Fatal(err)
	}
	sb := storyboard{
		AngleTitle: angle, HookSummary: "How the team automated it",
		HookText:    "This is why the workflow changed everything",
		CaptionText: "Watch how the system works for the whole team.", Hashtags: []string{"#ai"},
		Scenes: scenes, ShotIDs: shotIDs, TopicID: topic.ID,
	}
	raw, _ := json.Marshal(sb)
	v, err := store.CreateStoryboard(ctx, topic, db.Storyboard{
		VoiceID: "en-US-AndrewNeural", Script: string(raw), Preset: monetize.Short40,
		AngleTitle: angle, HookSummary: sb.HookSummary, ShotIDs: shotIDs,
	}, pubAt)
	if err != nil {
		t.Fatal(err)
	}
	pub, _, err := store.CreateOrGetPublication(ctx, db.Publication{
		VariantID: v.ID, AccountID: accID, Platform: "youtube", ScheduledAt: db.FormatTime(pubAt),
	}, pubAt)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Writer().Exec(`UPDATE publications SET status='PUBLISHED', studio_visibility='public', published_at=? WHERE id=?`,
		db.FormatTime(pubAt), pub.ID); err != nil {
		t.Fatal(err)
	}
	if views > 0 {
		if err := store.SaveMetric(ctx, pub.ID, db.Metric{Views: &views}, nil, pubAt.Add(30*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	return topic, shots, pub
}

func mockLLMClient(t *testing.T, fn func(prompt string, attempt int32) string) (*llm.Client, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	orig := http.DefaultTransport
	http.DefaultTransport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		var body struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		n := calls.Add(1)
		reply := fn(body.Messages[0].Content, n)
		payload, _ := json.Marshal(map[string]any{
			"choices": []any{map[string]any{"message": map[string]string{"content": reply}}},
		})
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(string(payload))),
		}, nil
	})
	t.Cleanup(func() { http.DefaultTransport = orig })
	cfg := config.Config{
		LLMProvider: "openai", LLMBaseURL: "https://api.example.com/v1",
		LLMAPIKey: "sk-test-offline", LLMModel: "gpt-4o-mini",
	}
	return llm.NewClient(cfg, llm.NewCache(filepath.Join(t.TempDir(), "cache")), nil), &calls
}

func langStoryboardJSON(angle, summary, hook, caption, narration, tag string) string {
	scenes := make([]storyScene, 6)
	for i := range scenes {
		scenes[i] = storyScene{Narration: narration, Shot: i + 1, Mood: "tense"}
	}
	b, _ := json.Marshal(map[string]any{
		"angle_title": angle, "hook_summary": summary, "hook_text": hook,
		"caption_text": caption, "hashtags": []string{tag}, "scenes": scenes,
	})
	return string(b)
}

func spanishJSON(angle string) string {
	return langStoryboardJSON(angle,
		"Por qué este flujo cambia todo el sistema.",
		"Por qué el nuevo sistema es clave para ti",
		"Este es el método que funciona para los equipos de contenido.",
		"Este es el flujo de trabajo para los equipos que crean videos en la ciudad.", "#ia")
}

func ukrainianJSON(angle string) string {
	return langStoryboardJSON(angle,
		"Чому ця система працює для команди.",
		"Чому ця система змінює все для вас",
		"Це простий метод для команди та бренду на кожен день.",
		"Це система для команди, яка створює відео та отримує результат на ринку.", "#ші")
}

func TestClonePublicationIdempotencySanityRetryAndRunAuto(t *testing.T) {
	ctx := context.Background()
	root, store, gate, now := setupTestEnv(t)

	bSrc, err := store.CreateBrand(ctx, db.Brand{Slug: "src-en", Name: "Source EN", Niche: "tech", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC", VoiceID: "en-US-AndrewNeural"}, now)
	mustOK(t, err)
	bES, err := store.CreateBrand(ctx, db.Brand{
		Slug: "tgt-es", Name: "Target ES", Niche: "tech", Language: "es-ES", MarketCountry: "ES", TargetTimezone: "Europe/Madrid",
		VoiceID: "es-ES-AlvaroNeural", OfferURL: "https://offer.example.com/go", CTAText: "Enlace en el perfil",
	}, now)
	mustOK(t, err)
	mustOK(t, store.SetBrandPolicy(ctx, bES.ID, monetize.Policy{Preset: monetize.Short40, CTA: monetize.CTAAlways, Approve: monetize.ApproveQC}, now))
	bUK, err := store.CreateBrand(ctx, db.Brand{Slug: "tgt-uk", Name: "Target UK", Niche: "tech", Language: "uk-UA", MarketCountry: "UA", TargetTimezone: "Europe/Kyiv", VoiceID: "uk-UA-OstapNeural"}, now)
	mustOK(t, err)
	bOff, err := store.CreateBrand(ctx, db.Brand{Slug: "tgt-off", Name: "Paused DE", Niche: "tech", Language: "de-DE", MarketCountry: "DE", TargetTimezone: "Europe/Berlin"}, now)
	mustOK(t, err)
	accSrc, err := store.CreateAccount(ctx, db.PlatformAccount{BrandID: bSrc.ID, Platform: "youtube", Handle: "@src"}, now)
	mustOK(t, err)
	_, srcShots1, pub1 := seedSourceHit(t, ctx, store, root, bSrc.ID, accSrc.ID, "AI Agents", "Angle One", 7000, now.Add(-36*time.Hour))
	_, _, pub2 := seedSourceHit(t, ctx, store, root, bSrc.ID, accSrc.ID, "AI Video", "Angle Two", 8000, now.Add(-36*time.Hour))
	_, _, pubLow := seedSourceHit(t, ctx, store, root, bSrc.ID, accSrc.ID, "AI Low", "Angle Low", 400, now.Add(-36*time.Hour))

	var sawCorrection atomic.Bool
	client, calls := mockLLMClient(t, func(prompt string, attempt int32) string {
		if strings.Contains(prompt, "Previous output rejected") {
			sawCorrection.Store(true)
		}
		if strings.Contains(prompt, `"uk-UA"`) {
			if !sawCorrection.Load() {
				// Fails Sanity Gate (refusal + wrong language), triggers self-correction retry.
				return `{"angle_title":"Bad","hook_summary":"Bad","hook_text":"As an AI language model","caption_text":"Sorry, I cannot assist with that.","hashtags":["#ai"],"scenes":[{"narration":"English text only for this test.","shot":1,"mood":"tense"},{"narration":"English text only.","shot":2,"mood":"tense"},{"narration":"English text only.","shot":3,"mood":"tense"},{"narration":"English text only.","shot":4,"mood":"tense"},{"narration":"English text only.","shot":5,"mood":"tense"},{"narration":"English text only.","shot":6,"mood":"tense"}]}`
			}
			return ukrainianJSON("Кут Укр")
		}
		if strings.Contains(prompt, "AI Video") {
			return spanishJSON("Ángulo Dos ES")
		}
		return spanishJSON("Ángulo Uno ES")
	})

	svc := &Service{Root: root, Store: store, LLM: client.WithLedger(store), Sanity: gate, Now: func() time.Time { return now }}

	// 1. ClonePublication happy path (en-US -> es-ES): share_footage topic, shot reuse, MUTATED variant.
	res, err := svc.ClonePublication(ctx, pub1.ID, bES.ID)
	if err != nil || res.Reused || res.TargetVariantID == "" || res.TargetTopicID == "" {
		t.Fatalf("ClonePublication failed: res=%+v err=%v", res, err)
	}
	tgtTopic, err := store.GetTopic(ctx, res.TargetTopicID)
	if err != nil || !tgtTopic.ShareFootage || tgtTopic.Language != "es-ES" {
		t.Fatalf("target topic mismatch: %+v err=%v", tgtTopic, err)
	}
	clonedShots, err := store.ListTopicShots(ctx, tgtTopic.ID)
	if err != nil || len(clonedShots) != 6 {
		t.Fatalf("expected 6 cloned shots, got %d err=%v", len(clonedShots), err)
	}
	for i, sh := range clonedShots {
		if sh.FilePath != srcShots1[i].FilePath || sh.IsClean == nil || !*sh.IsClean || sh.Author != "Ann Lee" || sh.License != "Pexels License" {
			t.Fatalf("cloned shot %d mismatch: %+v", i, sh)
		}
	}
	vv, err := store.GetVariantView(ctx, res.TargetVariantID)
	if err != nil || vv.Status != "MUTATED" || vv.Language != "es-ES" || !vv.CTAApplied {
		t.Fatalf("target variant mismatch: %+v err=%v", vv, err)
	}
	var outSB storyboard
	if err := json.Unmarshal([]byte(vv.ScriptJSON), &outSB); err != nil || len(outSB.ShotIDs) != 6 || len(outSB.Scenes) != 6 {
		t.Fatalf("target script_json mismatch: %s err=%v", vv.ScriptJSON, err)
	}
	for i, sc := range outSB.Scenes {
		if sc.Shot != i+1 || outSB.ShotIDs[i] != clonedShots[i].ID {
			t.Fatalf("scene %d shot mapping mismatch: scene=%+v shotID=%s want=%s", i, sc, outSB.ShotIDs[i], clonedShots[i].ID)
		}
	}

	// 2. Idempotency: second call returns Reused=true with zero extra LLM calls.
	callsBefore := calls.Load()
	res2, err := svc.ClonePublication(ctx, pub1.ID, bES.ID)
	if err != nil || !res2.Reused || res2.TargetVariantID != res.TargetVariantID || calls.Load() != callsBefore {
		t.Fatalf("idempotency failed: res2=%+v calls=%d/%d err=%v", res2, calls.Load(), callsBefore, err)
	}

	// 3. Sanity rejection -> retry (en-US -> uk-UA).
	ukRes, err := svc.ClonePublication(ctx, pub1.ID, bUK.ID)
	if err != nil || !sawCorrection.Load() || ukRes.TargetVariantID == "" {
		t.Fatalf("expected Sanity retry to succeed, sawCorrection=%v res=%+v err=%v", sawCorrection.Load(), ukRes, err)
	}
	// Both clones know their own calls, the rejected attempt included.
	for id, want := range map[string]int{res.TargetVariantID: 1, ukRes.TargetVariantID: 2} {
		if u, err := store.VideoUsage(ctx, id); err != nil || u.Calls != want {
			t.Fatalf("LLM usage of the clone %s: %+v %v", id, u, err)
		}
	}

	// 4. RunAuto: enabled rule clones pub2 only (pub1 already cloned, pubLow below threshold); disabled rule ignored.
	if _, err := store.UpsertReplicationRule(ctx, db.ReplicationRule{
		SourceBrandID: bSrc.ID, TargetBrandID: bES.ID, MinViews24h: 5000, MinViews48h: 10000, Enabled: true,
	}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := store.UpsertReplicationRule(ctx, db.ReplicationRule{
		SourceBrandID: bSrc.ID, TargetBrandID: bOff.ID, MinViews24h: 1000, MinViews48h: 1000, Enabled: false,
	}, now); err != nil {
		t.Fatal(err)
	}
	autoRes, err := svc.RunAuto(ctx, 5)
	if err != nil || len(autoRes) != 1 || autoRes[0].SourcePubID != pub2.ID || autoRes[0].TargetBrandID != bES.ID {
		t.Fatalf("RunAuto mismatch: res=%+v err=%v (low=%s)", autoRes, err, pubLow.ID)
	}

	// 5. Missing shot file on disk records FAILED replication.
	if err := os.Remove(srcShots1[0].FilePath); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ClonePublication(ctx, pub1.ID, bOff.ID); err == nil {
		t.Fatal("expected error when source shot file is missing")
	}
	failedRep, err := store.GetReplicationBySourceAndTarget(ctx, pub1.ID, bOff.ID)
	if err != nil || failedRep.Status != "FAILED" || failedRep.ErrorReason == "" {
		t.Fatalf("expected FAILED replication record, got %+v err=%v", failedRep, err)
	}
}
