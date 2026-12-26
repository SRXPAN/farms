package doctor

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"farms/internal/config"
)

func TestWhisperVulkanRequiresPinnedModelHash(t *testing.T) {
	root := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const model = "tools/models/whisper/ggml-small.bin"
	write(".env", "WHISPER_BACKEND=whisper_cpp_vulkan\n")
	cfg, err := config.Load(filepath.Join(root, ".env"))
	if err != nil {
		t.Fatal(err)
	}
	expect := func(step string, want Status) {
		t.Helper()
		if got := checkWhisperVulkan(root, cfg); got.Status != want {
			t.Fatalf("%s: %+v, want %s", step, got, want)
		}
	}
	expect("nothing installed", StatusWARN)
	write("tools/whisper-cpp/whisper-cli.exe", "bin")
	write(model, "weights")
	expect("model without a pinned hash", StatusWARN)

	sum := sha256.Sum256([]byte("weights"))
	entry := `{"schema_version":1,"models":[{"id":"w","path":%q,"sha256":%q}]}`
	write("config/models_manifest.json", fmt.Sprintf(entry, model, hex.EncodeToString(sum[:])))
	expect("verified model", StatusOK)
	write(model, "tampered")
	expect("tampered model", StatusFAIL)
}
