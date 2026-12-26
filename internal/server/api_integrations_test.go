package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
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
