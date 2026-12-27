package pipeline

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/feeds"
	"farms/internal/models"
)

// TestTextHelperAdapter stands in for semantic_embed and article_extract. Texts about money share one axis.
func TestTextHelperAdapter(t *testing.T) {
	if os.Getenv("GO_WANT_PIPE_HELPER") != "1" {
		return
	}
	raw, _ := io.ReadAll(os.Stdin)
	var req models.AdapterRequest
	_ = json.Unmarshal(raw, &req)
	if html, ok := req.Payload["html"].(string); ok {
		writeResult(map[string]any{"title": "T", "author": "Olena Koval", "published_date": "2026-12-20", "extracted_text": "seen:" + html})
	}
	if log := os.Getenv("PIPE_EMBED_LOG"); log != "" {
		f, _ := os.OpenFile(log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		_, _ = f.WriteString("call\n")
		_ = f.Close()
	}
	if os.Getenv("PIPE_EMBED_SKIP") != "" {
		writeResult(map[string]any{"vectors": []any{}, "model_id": SemanticModelID, "model_version": SemanticModelVersion, "skipped": true, "reason": "no model"})
	}
	texts, _ := req.Payload["texts"].([]any)
	if images, ok := req.Payload["images"].([]any); ok { // a still of a test holds its own scores by word
		rows := make([][]*float64, len(texts))
		for i, text := range texts {
			rows[i] = make([]*float64, len(images))
			for j, file := range images {
				raw, _ := os.ReadFile(file.(string))
				var known map[string]float64
				_ = json.Unmarshal(raw, &known)
				for word, score := range known {
					if strings.Contains(text.(string), word) || rows[i][j] == nil && word == "*" {
						rows[i][j] = &score
					}
				}
			}
		}
		writeResult(map[string]any{"scores": rows, "skipped": false})
	}
	var vecs [][]float32
	for _, item := range texts {
		text, _ := item.(string)
		vec := make([]float32, semanticDims)
		if strings.Contains(text, "economy") || strings.Contains(text, "money") {
			vec[0] = 1
		} else {
			vec[1+len(text)%300] = 1
		}
		vecs = append(vecs, vec)
	}
	writeResult(map[string]any{"vectors": vecs, "model_id": SemanticModelID, "model_version": SemanticModelVersion, "dims": semanticDims, "skipped": false})
}

func writeTextAdapter(t *testing.T, root, name string, runtime models.Runtime) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "adapters", "ingestion", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(models.AdapterManifest{Name: strings.ReplaceAll(name, "_", "-"), Stage: models.StageIngestion, Runtime: runtime,
		EntryCommand: []string{exe, "-test.run=^TestTextHelperAdapter$"}, SchemaVersion: "1.1", MinToolVersion: "1.0.0", TimeoutSec: 30, IdleTimeoutSec: 15})
	if err := os.WriteFile(filepath.Join(dir, "adapter.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func embedCalls(t *testing.T, log string) int {
	t.Helper()
	b, err := os.ReadFile(log)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return strings.Count(string(b), "call\n")
}

// A paraphrase that shares no words with the used angle is sent back, and both kinds of vectors are kept.
func TestStoryboardRejectsParaphrasedAngle(t *testing.T) {
	replies := []string{"Secret economy", "Hidden money machine", "Weather over Vice City"}
	f := newMoneyFarm(t, func(_ string, call int) string {
		return storyReply(replies[min(call, len(replies))-1], plainCaption, 13)
	})
	log := filepath.Join(t.TempDir(), "calls")
	t.Setenv("PIPE_EMBED_LOG", log)
	ctx := context.Background()

	// The first video predates the adapter, so its angle has no vector yet.
	if _, err := f.generateTopicVideos(ctx, f.topic.ID, 1); err != nil {
		t.Fatal(err)
	}
	writeTextAdapter(t, f.Root, "semantic_embed", models.RuntimeBinary)
	res, err := f.generateTopicVideos(ctx, f.topic.ID, 1)
	if err != nil || len(res.Created) != 1 {
		t.Fatalf("second video: %+v %v", res, err)
	}
	if len(f.prompts) != 3 {
		t.Fatalf("LLM calls = %d, want the paraphrase rejected once", len(f.prompts))
	}
	angles, _ := f.Store.ListTopicAngles(ctx, f.topic.ID)
	if len(angles) != 2 || angles[0].AngleTitle == "Hidden money machine" || angles[1].AngleTitle == "Hidden money machine" {
		t.Fatalf("angles: %+v", angles)
	}
	vecs, err := AngleVectors(ctx, f.Store, "brand_en", angles)
	if err != nil || len(vecs) != 2 {
		t.Fatalf("stored vectors: %d %v", len(vecs), err)
	}
	// One start per checked script; saving the accepted angle reuses its vector.
	if n := embedCalls(t, log); n != 2 {
		t.Fatalf("adapter starts = %d, want 2", n)
	}
}

func TestStoryboardWithoutModelStaysLexical(t *testing.T) {
	replies := []string{"Secret economy", "Hidden money machine"}
	f := newMoneyFarm(t, func(_ string, call int) string { return storyReply(replies[min(call, 2)-1], plainCaption, 13) })
	log := filepath.Join(t.TempDir(), "calls")
	t.Setenv("PIPE_EMBED_LOG", log)
	t.Setenv("PIPE_EMBED_SKIP", "1")
	writeTextAdapter(t, f.Root, "semantic_embed", models.RuntimeBinary)
	res, err := f.generateTopicVideos(context.Background(), f.topic.ID, 2)
	if err != nil || len(res.Created) != 2 || len(f.prompts) != 2 {
		t.Fatalf("%+v prompts=%d %v", res, len(f.prompts), err)
	}
	if n := embedCalls(t, log); n != 1 {
		t.Fatalf("a missing model was probed %d times in one run", n)
	}
}

func TestAngleVectorsRules(t *testing.T) {
	f := newMoneyFarm(t, func(string, int) string { return "" })
	ctx := context.Background()
	writeTextAdapter(t, f.Root, "semantic_embed", models.RuntimeBinary)
	used := []db.TopicAngle{{ID: "ang_1", TopicID: f.topic.ID, AngleTitle: "Secret economy", HookSummary: "why"}}

	stale := make([]float32, semanticDims)
	stale[5] = 1
	for _, v := range []db.SemanticVector{
		{EntityID: "ang_1", ModelID: "other/model", ModelVersion: "1", TextHash: AngleTextHash("Secret economy", "why")},
		{EntityID: "ang_1", ModelID: SemanticModelID, ModelVersion: "0", TextHash: AngleTextHash("Secret economy", "why")},
	} {
		v.EntityType, v.BrandID, v.Vector = "angle", "brand_en", stale
		if err := f.Store.UpsertSemanticEmbedding(ctx, v, regressNow); err != nil {
			t.Fatal(err)
		}
	}
	if vecs, err := AngleVectors(ctx, f.Store, "brand_en", used); err != nil || len(vecs) != 0 {
		t.Fatalf("vectors of another model or version were used: %d %v", len(vecs), err)
	}
	check := func(mode string) error {
		a := f.newAngleVectors(f.topic)
		a.load(ctx, used)
		return a.check(ctx, mode, "Hidden money machine", "how")
	}
	if check("strict") == nil || check("balanced") == nil {
		t.Fatal("a paraphrase must be rejected")
	}
	if err := check("free"); err != nil {
		t.Fatalf("free mode allows another take: %v", err)
	}
	if vecs, _ := AngleVectors(ctx, f.Store, "brand_en", used); len(vecs) != 1 || vecs["ang_1"][0] != 1 {
		t.Fatal("the outdated vector was not refreshed")
	}
}

func TestArticleExtractorRunsAdapter(t *testing.T) {
	f := newMoneyFarm(t, func(string, int) string { return "" })
	if ArticleExtractor(f.Root, f.Config, f.Store, nil) != nil {
		t.Fatal("no adapter: pages must not be fetched")
	}
	writeTextAdapter(t, f.Root, "article_extract", models.RuntimeUVPython)
	if ArticleExtractor(f.Root, f.Config, f.Store, nil) != nil {
		t.Fatal("no .venv: uv must not be started")
	}
	writeTextAdapter(t, f.Root, "article_extract", models.RuntimeBinary)
	got, err := ArticleExtractor(f.Root, f.Config, f.Store, nil)(context.Background(), "<p>x</p>", "https://example.com/a", "H")
	if err != nil || got != (feeds.ArticleContent{Title: "T", Author: "Olena Koval", PublishedDate: "2026-12-20", Text: "seen:<p>x</p>"}) {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestFactsPromptIsBounded(t *testing.T) {
	block := FormatFactsForPrompt(&db.ArticleFact{Title: "T", ExtractedText: strings.Repeat("Новина про місто. ", 2000)}, "")
	if len(block) > maxFactPromptBytes+1000 || !strings.HasSuffix(block, "</article_facts>") || strings.Contains(block, "\uFFFD") {
		t.Fatalf("prompt block of %d bytes", len(block))
	}
}

// The real adapters, offline. Skipped where their environment or model is not installed.
func TestRealTextAdapters(t *testing.T) {
	root, _ := filepath.Abs(filepath.Join("..", ".."))
	store := openRegressStore(t, t.TempDir())
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	t.Setenv("UV_OFFLINE", "1")
	extract := ArticleExtractor(root, config.Config{HardwareDevice: "cpu"}, store, nil)
	models, _ := filepath.Glob(filepath.Join(root, "tools", "models", "fastembed", "*", "snapshots", "*", "*.onnx"))
	if _, _, err := textAdapter(root, "semantic_embed"); extract == nil || err != nil || len(models) == 0 {
		t.Skip("article_extract, semantic_embed or its model is not installed")
	}
	para := "<p>The studio shipped firmware 4.2 today with lower frame latency and expanded cloud save quotas for all owners.</p>"
	started := time.Now()
	got, err := extract(ctx, `<html><head><title>Firmware 4.2</title><script type="application/ld+json">{"@context":"https://schema.org","@type":"NewsArticle","datePublished":"2026-12-20","author":{"@type":"Person","name":"Olena Koval"}}</script></head><body><article><h1>Firmware 4.2</h1>`+para+para+`</article></body></html>`,
		"https://news.example.com/a", "Firmware 4.2")
	if err != nil || got.Author != "Olena Koval" || got.PublishedDate != "2026-12-20" || !strings.Contains(got.Text, "firmware 4.2") || strings.Contains(got.Text, "<p>") {
		t.Fatalf("article: %+v %v", got, err)
	}
	t.Logf("article_extract: %s", time.Since(started).Round(time.Millisecond))

	eng, _, err := BuildEngine(ctx, root, config.Config{HardwareDevice: "cpu"}, store, nil)
	if err != nil {
		t.Fatal(err)
	}
	started = time.Now()
	vecs, err := eng.embedTexts(ctx, "brand_en", []string{
		angleText("Secret economy in GTA 6", "Hidden market loop earns players money"),
		angleText("The hidden money system of GTA 6", "A concealed trading cycle makes players rich"),
		angleText("GTA 6 police AI", "Cops now remember your car")})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("semantic_embed: %s", time.Since(started).Round(time.Millisecond))
	if same, other := db.CosineSimilarity(vecs[0], vecs[1]), db.CosineSimilarity(vecs[0], vecs[2]); same < DefaultSemanticThreshold || other >= DefaultSemanticThreshold {
		t.Fatalf("paraphrase %.2f, different angle %.2f", same, other)
	}
}
