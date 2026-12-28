package doctor

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func put(t *testing.T, root string, names ...string) {
	t.Helper()
	for _, name := range names {
		full := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// What the buyer sees on a clean PC after the base parts and one voice are installed.
func TestInstalledCopyAsksOnlyForItsOwnParts(t *testing.T) {
	root := t.TempDir()
	put(t, root, "tools/models/piper/uk_UA-ukrainian_tts-medium.onnx", "tools/models/piper/uk_UA-ukrainian_tts-medium.onnx.json")
	deps := healthyDeps(time.Now())
	deps.Installed = true
	deps.LookPath = func(file string) (string, error) {
		if file == "ffmpeg" || file == "ffprobe" {
			return `C:\tools\` + file + ".exe", nil
		}
		return "", errors.New("not found")
	}
	deps.ProbeBrowser = func(context.Context) (string, error) { t.Error("немає що перевіряти"); return "", nil }
	deps.ProbeTTS = func(_ context.Context, _, provider, lang string) (string, error) { return provider + lang, nil }
	env := writeValidEnv(t, map[string]string{"HARDWARE_DEVICE": "cpu", "TTS_PROVIDER": "local"})
	checks := Run(context.Background(), deps, root, env)
	for _, name := range []string{"exiftool", "yt-dlp", "uv", "git", "node", "camoufox", "tts:local:en-US", "tts:local:pl-PL"} {
		if c := findCheck(t, checks, name); c.Status != StatusSKIP || c.Required {
			t.Errorf("%s: %+v", name, c)
		}
	}
	if c := findCheck(t, checks, "tts:local:uk-UA"); c.Status != StatusOK {
		t.Errorf("встановлений голос: %+v", c)
	}
	if HasFailures(checks) {
		t.Errorf("зайві помилки: %+v", checks)
	}
}

func TestInstalledCopyNamesWhatIsMissing(t *testing.T) {
	deps := healthyDeps(time.Now())
	deps.Installed = true
	deps.LookPath = func(string) (string, error) { return "", errors.New("not found") }
	deps.ProbeTTS = func(context.Context, string, string, string) (string, error) { return "", nil }
	root := t.TempDir()
	checks := Run(context.Background(), deps, root, writeValidEnv(t, map[string]string{"HARDWARE_DEVICE": "cpu", "TTS_PROVIDER": "local"}))
	for _, name := range []string{"ffmpeg", "ffprobe", "tts:local"} {
		if c := findCheck(t, checks, name); c.Status != StatusFAIL || !strings.Contains(c.Detail, "Встановлення") {
			t.Errorf("%s: %+v", name, c)
		}
	}
	// A half of a voice is damage, not a choice of the buyer.
	put(t, root, "tools/models/piper/pl_PL-darkman-medium.onnx")
	checks = Run(context.Background(), deps, root, writeValidEnv(t, map[string]string{"HARDWARE_DEVICE": "cpu", "TTS_PROVIDER": "local"}))
	if c := findCheck(t, checks, "tts:local:pl-PL"); c.Status != StatusFAIL {
		t.Errorf("пошкоджений голос: %+v", c)
	}
}

// A loaded PC needs longer than the first limit: this is neither a missing nor a broken program.
func TestSlowProgramIsNotAFailure(t *testing.T) {
	for _, program := range []string{"ffmpeg", "scrcpy"} {
		for _, always := range []bool{false, true} {
			deps := healthyDeps(time.Now())
			deps.waitScale = 500 // 20 and 90 ms
			var calls atomic.Int32
			run := deps.Run
			deps.Run = func(ctx context.Context, name string, args ...string) (string, error) {
				if name == program && (calls.Add(1) == 1 || always) {
					<-ctx.Done()
					return "", errors.New("exit status 1") // Windows reports a stopped process like this
				}
				return run(ctx, name, args...)
			}
			c := findCheck(t, Run(context.Background(), deps, t.TempDir(), writeValidEnv(t, map[string]string{"HARDWARE_DEVICE": "cpu"})), program)
			want := StatusOK
			if always {
				want = StatusWARN
			}
			if c.Status != want || calls.Load() != 2 {
				t.Errorf("%s, завжди повільний=%v: %+v, запусків %d", program, always, c, calls.Load())
			}
		}
	}
	deps := healthyDeps(time.Now())
	deps.Run = func(context.Context, string, ...string) (string, error) {
		return "", errors.New("exit status 0xc0000135")
	}
	if c := findCheck(t, Run(context.Background(), deps, t.TempDir(), writeValidEnv(t, map[string]string{"HARDWARE_DEVICE": "cpu"})), "ffmpeg"); c.Status != StatusFAIL {
		t.Errorf("зламана програма: %+v", c)
	}
}
