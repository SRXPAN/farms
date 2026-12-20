package pipeline

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestRegionalVoiceCatalog(t *testing.T) {
	root := t.TempDir()
	for lang, pair := range map[string][2]string{
		"en-GB": {"Ryan", "Sonia"}, "fr-FR": {"Henri", "Denise"}, "de-DE": {"Conrad", "Katja"},
	} {
		for _, name := range pair {
			if !VoiceChoice(root, lang, "edge", lang+"-"+name+"Neural") {
				t.Fatal(lang, name)
			}
		}
		if VoiceChoice(root, lang, "edge", "en-US-AndrewNeural") || VoiceChoice(root, lang, "piper", piperNames[speechKey(lang)]) {
			t.Fatal("wrong locale or missing model", lang)
		}
		dir := filepath.Join(root, "tools", "models", "piper")
		model := filepath.Join(dir, piperNames[speechKey(lang)]+".onnx")
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		for _, file := range []string{model, model + ".json"} {
			if err := os.WriteFile(file, []byte("x"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if !VoiceChoice(root, lang, "piper", piperNames[speechKey(lang)]) {
			t.Fatal(lang)
		}
	}
	if VoiceChoice(root, "en-US", "edge", "en-GB-RyanNeural") {
		t.Fatal("British default leaked into US")
	}
	dir := filepath.Join(root, "tools", "models", "kokoro")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "kokoro-v1.0.onnx"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	archive := zip.NewWriter(&b)
	for _, key := range []string{"af_heart", "bf_emma", "bm_george", "ff_siwis"} {
		f, err := archive.Create(key + ".npy")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write([]byte("voice")); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "voices-v1.0.bin"), b.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	for lang, keys := range map[string]map[string]bool{
		"en-GB": {"bf_emma": true, "bm_george": true, "bf_lily": false, "af_heart": false, "ff_siwis": false},
		"fr-FR": {"ff_siwis": true, "bm_george": false},
		"de-DE": {"af_heart": false, "ff_siwis": false},
	} {
		for key, want := range keys {
			if VoiceChoice(root, lang, "kokoro", key) != want {
				t.Fatal(lang, key, want)
			}
		}
	}
}
