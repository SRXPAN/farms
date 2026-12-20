package doctor

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLiveTTS(t *testing.T) {
	if os.Getenv("FARMS_TTS_SMOKE") != "1" {
		t.Skip("opt-in external TTS service")
	}
	for _, c := range checkTTS(context.Background(), DefaultDeps(), "../..", "auto") {
		t.Log(c.Name, c.Status, c.Detail)
		if c.Status != StatusOK && !(c.Status == StatusSKIP && !c.Required) {
			t.Fail()
		}
	}
}

func TestTTSModes(t *testing.T) {
	for mode, want := range map[string]int{"edge": 7, "local": 7, "auto": 14} {
		d := Deps{ProbeTTS: func(ctx context.Context, root, provider, lang string) (string, error) {
			if mode != "auto" && mode != provider {
				t.Fatalf("unexpected %s in %s", provider, mode)
			}
			return "", os.ErrNotExist
		}}
		checks := checkTTS(context.Background(), d, ".", mode)
		if len(checks) != want || !HasFailures(checks) {
			t.Fatalf("%s: %+v", mode, checks)
		}
		if mode == "auto" && checks[0].Status != StatusWARN {
			t.Fatal("edge outage must warn in auto")
		}
	}
}

func TestOptionalKokoroChecksProjectRootAndProbesEngine(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "tools", "models", "kokoro")
	write := func(name, contents string) {
		t.Helper()
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	calls := 0
	var probeErr error
	d := Deps{ProbeTTS: func(_ context.Context, gotRoot, engine, lang string) (string, error) {
		calls++
		if gotRoot != root || engine != "kokoro" || lang != "en-US" {
			t.Fatalf("unexpected probe %s %s %s", gotRoot, engine, lang)
		}
		return "kokoro/af_heart", probeErr
	}}
	verify := func(mode string, want Status, probes int) {
		t.Helper()
		c := checkKokoro(context.Background(), d, root, mode)
		if c.Required || c.Name != "tts:kokoro" || c.Status != want || calls != probes ||
			strings.Contains(c.Detail, "private diagnostic") {
			t.Fatalf("mode %s: %+v, %d probes", mode, c, calls)
		}
	}
	verify("auto", StatusSKIP, 0)
	write("kokoro-v1.0.onnx", "stub")
	verify("auto", StatusWARN, 0)
	write("voices-v1.0.bin", "")
	verify("local", StatusWARN, 0)
	write("voices-v1.0.bin", "stub")
	verify("edge", StatusSKIP, 0)
	verify("auto", StatusOK, 1)
	probeErr = errors.New("private diagnostic")
	verify("local", StatusWARN, 2)
}
