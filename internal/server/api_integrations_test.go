package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestIntegrationsStateReadsTypedConfigFieldsAndValidTTSPlaceholder(t *testing.T) {
	srv, _, _ := newTestServer(t)
	t.Setenv("TELEGRAM_BOT_TOKEN", "123456789:ABCDEFGH_SECRET_TOKEN")
	t.Setenv("TELEGRAM_CHAT_ID", "-1001234567890")
	envContent := "" +
		"HARDWARE_DEVICE=auto\n" +
		"LLM_PROVIDER=openai\n" +
		"LLM_BASE_URL=http://127.0.0.1:1234/v1\n" +
		"LLM_MODEL=test-model\n" +
		"TELEGRAM_BOT_TOKEN=123456789:ABCDEFGH_SECRET_TOKEN\n" +
		"TELEGRAM_CHAT_ID=-1001234567890\n" +
		"DISK_MIN_FREE_GB=20\n" +
		"JITTER_MIN_MINUTES=-15\n" +
		"JITTER_MAX_MINUTES=15\n" +
		"HTTP_ADDR=127.0.0.1:8080\n" +
		"TTS_PROVIDER=local\n"
	if err := os.WriteFile(srv.opts.EnvPath, []byte(envContent), 0o600); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/integrations", nil)
	req.Host = "127.0.0.1:8080"
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Fields []integrationKeyState `json:"fields"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	byKey := map[string]integrationKeyState{}
	for _, f := range resp.Fields {
		byKey[f.Key] = f
	}
	for _, key := range []string{"TELEGRAM_BOT_TOKEN", "TELEGRAM_CHAT_ID", "HARDWARE_DEVICE", "DISK_MIN_FREE_GB", "TTS_PROVIDER"} {
		f, ok := byKey[key]
		if !ok {
			t.Fatalf("missing field %s", key)
		}
		if !f.Set {
			t.Fatalf("expected %s to be set=true, got %+v", key, f)
		}
	}
	if got := byKey["TELEGRAM_BOT_TOKEN"].Masked; got == "" || got == "123456789:ABCDEFGH_SECRET_TOKEN" {
		t.Fatalf("expected masked TELEGRAM_BOT_TOKEN, got %q", got)
	}
	if got := byKey["DISK_MIN_FREE_GB"].Masked; got != "20" {
		t.Fatalf("expected DISK_MIN_FREE_GB=20, got %q", got)
	}
	if got := byKey["TTS_PROVIDER"].Placeholder; got != "auto / edge / local" {
		t.Fatalf("expected TTS_PROVIDER placeholder 'auto / edge / local', got %q", got)
	}
}

// The key of the writing model is set from the settings page. It is stored, masked and never echoed.
func TestWritingModelKey(t *testing.T) {
	srv, _, _ := newTestServer(t)
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer model.Close()
	env := "LLM_PROVIDER=openai\nLLM_BASE_URL=" + model.URL + "/v1\nLLM_MODEL=test-model\nLLM_API_KEY=\n"
	if err := os.WriteFile(srv.opts.EnvPath, []byte(env), 0o600); err != nil {
		t.Fatal(err)
	}
	const key = "test-writing-model-key"
	body := map[string]any{"check": "llm", "values": map[string]string{"LLM_API_KEY": key}, "recheck": true}
	rec := do(t, srv.Handler(), "POST", "/api/integrations", body, nil)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), key) || !strings.Contains(rec.Body.String(), "\"FAIL\"") {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	raw, err := os.ReadFile(srv.opts.EnvPath)
	if err != nil || !strings.Contains(string(raw), "LLM_API_KEY="+key) {
		t.Fatal("the key was not stored", err)
	}
	body["values"] = map[string]string{"LLM_BASE_URL": "http://example.com"}
	if rec = do(t, srv.Handler(), "POST", "/api/integrations", body, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("only the key may change here: %d", rec.Code)
	}
}
