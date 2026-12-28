package server

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/db"
)

func seedLocalVoiceForTest(t *testing.T, root, locale string) {
	t.Helper()
	dir := filepath.Join(root, "tools", "models", "piper")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	name := "uk_UA-ukrainian_tts-medium.onnx"
	if locale == "en-GB" {
		name = "en_GB-cori-medium.onnx"
	} else if locale == "de-DE" {
		name = "de_DE-thorsten-medium.onnx"
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte("stub-onnx"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name+".json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestReadinessMatrixUX1(t *testing.T) {
	s, _ := newcomer(t)
	h := s.Handler()
	get := func(query string) readinessView {
		t.Helper()
		rec := do(t, h, http.MethodGet, "/api/readiness?"+query, nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/readiness?%s: %d %s", query, rec.Code, rec.Body)
		}
		var v readinessView
		if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}

	// Row 2: explicit local TTS without installed voice blocks own_text with one install action.
	t.Setenv("TTS_PROVIDER", "local")
	t.Setenv("LLM_PROVIDER", "off")
	if err := os.WriteFile(s.opts.EnvPath, []byte("TTS_PROVIDER=local\nLLM_PROVIDER=off\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	v := get("goal=own_text&language=uk-UA")
	if v.Status != "blocked" || v.Title != "Встановити голос" {
		t.Fatalf("missing voice own_text: %+v", v)
	}

	// Row 1: voice exists, no model and no channel -> ready for own_text, blocked for topic_ai.
	seedLocalVoiceForTest(t, s.opts.Root, "uk-UA")
	vOwn := get("goal=own_text&language=uk-UA")
	if vOwn.Status != "ready" || vOwn.Title != "Можна створити відео" {
		t.Fatalf("expected own_text ready without LLM: %+v", vOwn)
	}
	vTopic := get("goal=topic_ai&language=uk-UA")
	if vTopic.Status != "blocked" || vTopic.Title != "Підключити модель" {
		t.Fatalf("expected topic_ai blocked without LLM: %+v", vTopic)
	}
	vDel := get("goal=delivery&language=uk-UA")
	if vDel.Status != "ready" || !strings.Contains(vDel.OptionalNote, "за бажання") {
		t.Fatalf("expected optional channel message for delivery: %+v", vDel)
	}

	// Row 3: unreachable/failed model still allows own_text.
	t.Setenv("LLM_PROVIDER", "lmstudio")
	t.Setenv("LLM_BASE_URL", "http://127.0.0.1:9/v1")
	t.Setenv("LLM_MODEL", "qwen")
	if err := os.WriteFile(s.opts.EnvPath, []byte("TTS_PROVIDER=local\nLLM_PROVIDER=lmstudio\nLLM_BASE_URL=http://127.0.0.1:9/v1\nLLM_MODEL=qwen\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := get("goal=own_text&language=uk-UA"); got.Status != "ready" {
		t.Fatalf("dead model must not block own_text: %+v", got)
	}
	if got := get("goal=topic_ai&language=uk-UA"); got.Status != "blocked" {
		t.Fatalf("dead model must block topic_ai: %+v", got)
	}

	// Row 5: expired channel session blocks delivery only.
	b, err := s.opts.Store.CreateNamedBrand(context.Background(), db.Brand{
		Name: "Test", Niche: "niche", Language: "uk-UA", MarketCountry: "UA", TargetTimezone: "Europe/Kyiv", TemplateID: "default",
	}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	acc, err := s.opts.Store.RegisterAccount(context.Background(), db.PlatformAccount{
		BrandID: b.ID, Platform: "youtube", Handle: "@test", ExecutionMode: "manual_outbox",
	}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.opts.Store.Writer().Exec("UPDATE platform_accounts SET account_status='NEEDS_HUMAN' WHERE id=?", acc.ID); err != nil {
		t.Fatal(err)
	}
	if got := get("goal=own_text&brand=" + b.ID); got.Status != "ready" {
		t.Fatalf("expired channel must not block own_text: %+v", got)
	}
	if got := get("goal=delivery&brand=" + b.ID); got.Status != "blocked" || got.Title != "Відновити сесію" {
		t.Fatalf("expired channel must block delivery: %+v", got)
	}

	// Row 4: low disk blocks creation cleanly.
	t.Setenv("LLM_PROVIDER", "off")
	t.Setenv("DISK_MIN_FREE_GB", "999999")
	if err := os.WriteFile(s.opts.EnvPath, []byte("TTS_PROVIDER=local\nLLM_PROVIDER=off\nDISK_MIN_FREE_GB=999999\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := get("goal=own_text&language=uk-UA"); got.Status != "blocked" || got.Title != "Звільнити місце" {
		t.Fatalf("low disk must block own_text: %+v", got)
	}
}
