package server

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestIntegrationsMaskedReadAndSave(t *testing.T) {
	s, _, _, _ := workbench(t)
	h := s.Handler()

	secret := "pxl_super_secret_token_9876"
	rec := do(t, h, "POST", "/api/integrations", map[string]any{
		"check":   "stocks:pexels",
		"recheck": true,
		"values":  map[string]string{"PEXELS_API_KEY": secret},
	}, nil)
	if rec.Code != 200 {
		t.Fatalf("save integration: code=%d body=%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), secret) {
		t.Fatal("raw secret leaked in POST response")
	}

	getRec := do(t, h, "GET", "/api/integrations?check=stocks:pexels", nil, nil)
	if getRec.Code != 200 {
		t.Fatalf("get integration: code=%d body=%s", getRec.Code, getRec.Body.String())
	}
	if strings.Contains(getRec.Body.String(), secret) {
		t.Fatal("raw secret leaked in GET response")
	}
	var payload struct {
		Fields []integrationKeyState `json:"fields"`
	}
	if err := json.Unmarshal(getRec.Body.Bytes(), &payload); err != nil || len(payload.Fields) != 1 {
		t.Fatalf("unexpected get payload: %+v err=%v", payload, err)
	}
	if !payload.Fields[0].Set || !strings.Contains(payload.Fields[0].Masked, "*") {
		t.Fatalf("expected masked set field, got %+v", payload.Fields[0])
	}

	envRaw, err := os.ReadFile(s.opts.EnvPath)
	if err != nil || !strings.Contains(string(envRaw), "PEXELS_API_KEY="+secret) {
		t.Fatalf("expected .env to contain PEXELS_API_KEY, err=%v", err)
	}

	badRec := do(t, h, "POST", "/api/integrations", map[string]any{
		"check":  "stocks:pexels",
		"values": map[string]string{"TELEGRAM_BOT_TOKEN": "123:bad"},
	}, nil)
	if badRec.Code != 400 {
		t.Fatalf("expected 400 for cross-module key, got %d", badRec.Code)
	}
}
