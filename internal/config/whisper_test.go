package config

import (
	"path/filepath"
	"testing"
)

// The shipped manifest must pin the default model, and an unknown model must stay unpinned.
func TestWhisperModelHashIsPinned(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	const small = "1be3a9b2063867b937e64e2ec7483364a79917e157fa98c5d94b5c1fffea987b"
	for path, want := range map[string]string{
		"": small,
		filepath.Join("tools", "models", "whisper", "ggml-small.bin"):       small,
		filepath.Join(root, "tools", "models", "whisper", "ggml-small.bin"): small,
		filepath.Join("tools", "models", "whisper", "ggml-large.bin"):       "",
	} {
		if got := (WhisperConfig{ModelPath: path}).PinnedModelSHA256(root); got != want {
			t.Errorf("model %q pinned as %q, want %q", path, got, want)
		}
	}
	if got := (WhisperConfig{}).PinnedModelSHA256(t.TempDir()); got != "" {
		t.Errorf("missing manifest returned %q", got)
	}
}
