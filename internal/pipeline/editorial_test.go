package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"unicode/utf8"

	"farms/internal/db"
	"farms/internal/llm"
	"farms/internal/recipes"
)

func TestVisionSubsetsPersistUntilResolved(t *testing.T) {
	ctx := context.Background()
	f := newMoneyFarm(t, func(string, int) string { return "" })
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct{ Content []struct{ Text string } }
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) != 1 || len(req.Messages[0].Content) != 4 {
			t.Error("expected prompt and 3 views")
			w.WriteHeader(400)
			return
		}
		n := calls.Add(1)
		if n == 2 && !strings.Contains(req.Messages[0].Content[0].Text, "[122 123 124") {
			t.Error("no missing list")
		}
		var shots []map[string]any
		for i := 1; i <= 16; i++ {
			if n < 3 && i != int(n) || n >= 3 && i <= 2 {
				continue
			}
			shots = append(shots, map[string]any{"n": i + 120, "is_clean": i != 2, "tags": []string{"scene", "view"}})
		}
		b, _ := json.Marshal(map[string]any{"shots": shots})
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": string(b)}}}})
	}))
	defer srv.Close()
	f.Config.LLMBaseURL = srv.URL + "/v1"
	f.LLM = llm.NewClient(f.Config, f.Cache, nil)
	first, err := f.scoutTopic(ctx, f.topic.ID)
	if err != nil || first.Clean != 1 || first.Rejected != 1 || first.Untagged != 14 || len(first.Warnings) == 0 {
		t.Fatal(first, err)
	}
	pending, err := f.Store.PendingVision(ctx, f.topic.ID)
	if err != nil || len(pending) != 1 || len(pending[0].IDs) != 14 {
		t.Fatal(pending, err)
	}
	f.LLM = llm.NewClient(f.Config, f.Cache, nil)
	second, err := f.scoutTopic(ctx, f.topic.ID)
	if err != nil || second.ShotsAdded != 0 || second.Clean != 14 || second.Untagged != 0 || calls.Load() != 3 {
		t.Fatal(second, err)
	}
	if q, err := f.Store.PendingVision(ctx, f.topic.ID); err != nil || len(q) != 0 {
		t.Fatal(q, err)
	}
}

func TestLanguageAndMemory(t *testing.T) {
	f := newMoneyFarm(t, func(string, int) string { return "" })
	for _, lang := range []string{"en-US", "uk-UA", "es-ES", "pl-PL", "de-DE"} {
		if err := f.checkLanguage(lang, "", true); err != nil {
			t.Fatal(err)
		}
	}
	if f.checkLanguage("de-DE", "uk-UA-OstapNeural", true) == nil || f.checkLanguage("xx", "", false) == nil {
		t.Fatal("unsupported combination")
	}
	if err := os.Remove(filepath.Join(f.Root, "tools", "models", "piper", piperNames["de"]+".onnx")); err != nil {
		t.Fatal(err)
	}
	if err := f.checkLanguage("de-DE", "", true); err != nil {
		t.Fatalf("auto may use Edge without local weights: %v", err)
	}
	f.Config.TTSProvider = "local"
	if f.checkLanguage("de-DE", "", true) == nil {
		t.Fatal("missing local model")
	}
	f.Config.TTSProvider = "edge"
	if err := f.checkLanguage("de-DE", "de-DE-KatjaNeural", true); err != nil {
		t.Fatal(err)
	}
	angles := make([]db.TopicAngle, 500)
	for i := range angles {
		angles[i] = db.TopicAngle{AngleTitle: fmt.Sprint("тема ", i), HookSummary: strings.Repeat("мова", 120)}
	}
	memory := storyMemory(angles, "feedback")
	if len(memory) > memoryBytes || !utf8.ValidString(memory) || !strings.Contains(memory, "тема 499") || strings.Contains(memory, "тема 0") {
		t.Fatal(memory)
	}
	if !similarAngle("How the new map changes driving forever!", "How the new map changes driving", 1) || similarAngle("Angle 1", "Angle 2", 1) {
		t.Fatal("similarity")
	}
}

func TestSubscribedDonorsAreTargeted(t *testing.T) {
	ctx := context.Background()
	f := newMoneyFarm(t, func(prompt string, n int) string {
		if strings.Contains(prompt, "hook_score") {
			return `{"clips":[{"start_ms":0,"end_ms":30000,"hook_score":0.9,"hook_type":"bold","summary":"a"},{"start_ms":30000,"end_ms":60000,"hook_score":0.9,"hook_type":"bold","summary":"b"}]}`
		}
		return `{"hook_text":"Як побудувати систему без зайвих витрат","caption_text":"Цей підхід дозволяє побудувати стабільну систему для вашого бренду щодня.","hashtags":[]}`
	})
	f.measured = "30"
	f.Config.IngestMaxSourceMinutes = 45
	f.Recipes, _ = recipes.LoadDir(filepath.Join(f.Root, "config", "recipes"))
	for _, id := range []string{"uk1", "uk2", "uk3"} {
		seedBrand(t, f.Store, id, "uk-UA")
	}
	manual, _, err := f.Store.AddOrGetSource(ctx, "https://youtu.be/other", regressNow)
	if err != nil {
		t.Fatal(err)
	}
	subscribe := func(brand string) db.Source {
		id, err := f.Store.AddChannel(ctx, brand, "https://youtube.com/@channel", 60)
		if err != nil {
			t.Fatal(err)
		}
		src, _, err := f.Store.AddChannelSource(ctx, "https://youtu.be/example", db.Channel{ID: id, Brand: brand, Platform: "youtube"}, regressNow)
		if err != nil {
			t.Fatal(err)
		}
		return src
	}
	src := subscribe("uk1")
	for i := 1; i <= 2; i++ {
		ids, err := f.Store.SubscribedWork(ctx, regressNow)
		if err != nil || len(ids) != 1 || !ids[src.ID] {
			t.Fatal(ids, err)
		}
		sum, err := f.runSubscriptions(ctx, "test", ids)
		if err != nil || sum.PublicationsExported != 1 {
			t.Fatal(sum, err)
		}
		vars, err := f.Store.ListVariantsBySource(ctx, src.ID)
		if err != nil || len(vars) != i {
			t.Fatal(vars, err)
		}
		for _, v := range vars {
			if v.BrandID == "uk3" || i == 1 && v.BrandID != "uk1" {
				t.Fatal("unexpected fanout", v.BrandID)
			}
		}
		if ids, err = f.Store.SubscribedWork(ctx, regressNow); err != nil || len(ids) != 0 {
			t.Fatal("already delivered", ids, err)
		}
		if i == 1 {
			subscribe("uk2")
		}
	}
	if m, err := f.Store.GetSource(ctx, manual.ID); err != nil || m.Status != "PENDING" {
		t.Fatal("unrelated manual job", m, err)
	}
}
