package doctor

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"farms/internal/config"
)

func modelStub(t *testing.T, root, engine, file string, body []byte) {
	t.Helper()
	dir := filepath.Join(root, "tools", "models", engine)
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, file), body, 0600); err != nil {
		t.Fatal(err)
	}
}

func kokoroStub(t *testing.T, root string, voices ...string) {
	t.Helper()
	modelStub(t, root, "kokoro", "kokoro-v1.0.onnx", []byte("stub"))
	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	for _, voice := range voices {
		f, err := writer.Create(voice + ".npy")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte("stub")); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	modelStub(t, root, "kokoro", "voices-v1.0.bin", buf.Bytes())
}

func TestDoctorLocaleMatrixSkipsOnlyOptionalMissingModels(t *testing.T) {
	root := t.TempDir()
	for _, voice := range []string{"en_US-lessac-medium", "uk_UA-ukrainian_tts-medium", "pl_PL-darkman-medium", "es_ES-sharvard-medium"} {
		for _, ext := range []string{".onnx", ".onnx.json"} {
			modelStub(t, root, "piper", voice+ext, []byte("stub"))
		}
	}
	kokoroStub(t, root, "af_heart", "bm_george", "ff_siwis")
	var mu sync.Mutex
	probes := map[string]int{}
	deps := healthyDeps(time.Now())
	deps.ProbeTTS = func(_ context.Context, got, provider, lang string) (string, error) {
		if got != root || lang == "ja-JP" {
			t.Fatalf("unexpected probe %s %s", got, lang)
		}
		mu.Lock()
		probes[provider+":"+lang]++
		mu.Unlock()
		return lang, nil
	}
	checks := Run(context.Background(), deps, root, writeValidEnv(t, map[string]string{"TTS_PROVIDER": "auto"}))
	if HasFailures(checks) {
		t.Fatalf("missing optional voices produced a failure: %+v", checks)
	}
	for _, lang := range []string{"en-US", "en-GB", "de-DE", "fr-FR", "uk-UA", "pl-PL", "es-ES"} {
		if c := findCheck(t, checks, "tts:edge:"+lang); c.Status != StatusOK || probes["edge:"+lang] != 1 {
			t.Errorf("missing Edge probe: %+v", c)
		}
		c := findCheck(t, checks, "tts:local:"+lang)
		if lang == "en-GB" || lang == "de-DE" || lang == "fr-FR" {
			if c.Status != StatusSKIP || c.Required || probes["local:"+lang] != 0 {
				t.Errorf("unexpected missing model probe: %+v", c)
			}
		} else if c.Status != StatusOK || !c.Required || probes["local:"+lang] != 1 {
			t.Errorf("missing required Piper probe: %+v", c)
		}
	}
	for name, lang := range map[string]string{"tts:kokoro": "en-US", "tts:kokoro:en-GB": "en-GB", "tts:kokoro:fr-FR": "fr-FR"} {
		if c := findCheck(t, checks, name); c.Status != StatusOK || c.Required || probes["kokoro:"+lang] != 1 {
			t.Errorf("Kokoro probe: %+v", c)
		}
	}
	if len(probes) != 14 {
		t.Errorf("unexpected probes %+v", probes)
	}
}

func TestPiperOnlyProbesCompleteModels(t *testing.T) {
	root := t.TempDir()
	modelStub(t, root, "piper", "de_DE-thorsten-medium.onnx", []byte("stub"))
	modelStub(t, root, "piper", "en_GB-cori-medium.onnx", nil)
	for _, ext := range []string{".onnx", ".onnx.json"} {
		modelStub(t, root, "piper", "fr_FR-siwis-medium"+ext, []byte("stub"))
	}
	var calls int
	d := Deps{ProbeTTS: func(_ context.Context, _, provider, lang string) (string, error) {
		calls++
		if provider != "local" || lang != "fr-FR" {
			t.Fatalf("unexpected probe %s %s", provider, lang)
		}
		return "piper", nil
	}}
	checks := checkTTS(context.Background(), d, root, "local")
	if calls != 1 || findCheck(t, checks, "tts:local:fr-FR").Status != StatusOK ||
		findCheck(t, checks, "tts:local:en-US").Status != StatusFAIL {
		t.Fatalf("calls=%d checks=%+v", calls, checks)
	}
	for _, lang := range []string{"en-GB", "de-DE"} {
		if c := findCheck(t, checks, "tts:local:"+lang); c.Status != StatusWARN || c.Required {
			t.Errorf("incomplete model: %+v", c)
		}
	}
}

func TestKokoroRecheckUsesOnlyInstalledLocale(t *testing.T) {
	root := t.TempDir()
	var calls int
	d := Deps{ProbeTTS: func(_ context.Context, _, provider, lang string) (string, error) {
		calls++
		if provider != "kokoro" || lang != "en-GB" {
			t.Fatalf("unexpected probe %s %s", provider, lang)
		}
		return "", errors.New("private diagnostic")
	}}
	verify := func(mode, lang string, want Status, count int) {
		t.Helper()
		name := "tts:kokoro:" + lang
		c, err := Recheck(context.Background(), d, root, config.Config{TTSProvider: mode}, name)
		if err != nil || c.Status != want || c.Required || c.Name != name || calls != count || strings.Contains(c.Detail, "private diagnostic") {
			t.Fatalf("recheck %+v calls=%d err=%v", c, calls, err)
		}
	}
	kokoroStub(t, root, "af_heart", "ff_other")
	verify("auto", "en-GB", StatusSKIP, 0)
	verify("local", "fr-FR", StatusSKIP, 0)
	kokoroStub(t, root, "bf_emma")
	verify("edge", "en-GB", StatusSKIP, 0)
	verify("local", "en-GB", StatusWARN, 1)
	modelStub(t, root, "kokoro", "voices-v1.0.bin", []byte("broken"))
	verify("auto", "fr-FR", StatusWARN, 1)
}
