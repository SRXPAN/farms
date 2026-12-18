package pipeline

import (
	"os"
	"path/filepath"
	"testing"

	"farms/internal/config"
	"farms/internal/db"
)

func TestTTSPayloadFollowsTheBrandEngine(t *testing.T) {
	e := &Engine{Root: t.TempDir(), Config: config.Config{TTSProvider: "auto"}}
	st := db.DefaultStudioBrand()
	for engine, want := range map[string][2]string{"": {"auto", ""}, "edge": {"edge", ""}, "kokoro": {"local", ""}, "piper": {"local", "piper"}} {
		st.TTSEngine, st.VADPauseMs = engine, 410
		p := e.ttsPayload(st, true)
		local, _ := p["local_engine"].(string)
		if p["provider"] != want[0] || local != want[1] || p["vad_max_pause_ms"] != 410 || p["vad_trim"] != true {
			t.Errorf("%q: %v", engine, p)
		}
	}
}

func TestVoiceEnginesAndSamples(t *testing.T) {
	root := t.TempDir()
	if got := VoiceEngines(root, "uk-UA"); got["kokoro"].OK || got["piper"].OK || !got["edge"].OK {
		t.Fatalf("no models: %+v", got)
	}
	piper := filepath.Join(root, "tools", "models", "piper")
	kokoro := filepath.Join(root, "tools", "models", "kokoro")
	for _, f := range []string{filepath.Join(piper, "en_US-lessac-medium.onnx"), filepath.Join(piper, "en_US-lessac-medium.onnx.json"),
		filepath.Join(kokoro, "kokoro-v1.0.onnx"), filepath.Join(kokoro, "voices-v1.0.bin")} {
		_ = os.MkdirAll(filepath.Dir(f), 0o755)
		if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got := VoiceEngines(root, "en-US"); !got["kokoro"].OK || !got["piper"].OK {
		t.Fatalf("english models: %+v", got)
	}
	if got := VoiceEngines(root, "de-DE"); got["kokoro"].OK || got["piper"].OK {
		t.Fatalf("german has no model here: %+v", got)
	}
	if SampleText("uk-UA") == SampleText("en-US") || SampleText("xx") != SampleText("en") {
		t.Fatal("samples follow the brand language with an English fallback")
	}
	if SamplePath(root, "../x") != "" || SamplePath(root, "var_1") != "" || SamplePath(root, "tts_missing") != "" {
		t.Fatal("only existing tts_ samples resolve")
	}
	dir := filepath.Join(root, "temp", "studio", "tts_abc")
	_ = os.MkdirAll(dir, 0o755)
	_ = os.WriteFile(filepath.Join(dir, "narration.mp3"), []byte("x"), 0o600)
	if SamplePath(root, "tts_abc") != filepath.Join(dir, "narration.mp3") {
		t.Fatal("an Edge sample is an MP3")
	}
	cuts := vadCuts(map[string]any{"vad_cuts": []any{[]any{1200.0, 340.0}, []any{"x", 1.0}, []any{-1.0, 3.0}, []any{5.0}}})
	if len(cuts) != 1 || cuts[0] != [2]int64{1200, 340} {
		t.Fatalf("cuts %v", cuts)
	}
}
