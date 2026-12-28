package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"farms/internal/config"
)

// tool returns a program of this checkout, the test is skipped without it.
func tool(t *testing.T, parts ...string) string {
	t.Helper()
	found, _ := filepath.Glob(filepath.Join(append([]string{"..", "..", "tools"}, parts...)...))
	if len(found) == 0 || runtime.GOOS != "windows" {
		t.Skip("немає " + filepath.Join(parts...))
	}
	full, err := filepath.Abs(found[0])
	if err != nil {
		t.Fatal(err)
	}
	return full
}

// A wrong file used to be saved without a word, and the phone or the proxy failed much later.
func TestProgramIsCheckedBeforeItIsSaved(t *testing.T) {
	s := connectFarm(t, "")
	note := filepath.Join(t.TempDir(), "adb.exe")
	if err := os.WriteFile(note, []byte("not a program"), 0o600); err != nil {
		t.Fatal(err)
	}
	adb, scrcpy := tool(t, "platform-tools", "adb.exe"), tool(t, "scrcpy", "scrcpy.exe")
	for name, try := range map[string]struct{ check, key, path, say string }{
		"absent":  {"adb", "ADB_PATH", filepath.Join(t.TempDir(), "adb.exe"), "немає"},
		"folder":  {"adb", "ADB_PATH", filepath.Dir(adb), "немає"},
		"text":    {"adb", "ADB_PATH", note, "не є програмою"},
		"another": {"adb", "ADB_PATH", scrcpy, "adb.exe"},
		"script":  {"scrcpy", "SCRCPY_PATH", filepath.Join(filepath.Dir(scrcpy), "scrcpy-console.bat"), "scrcpy.exe"},
		"restic":  {"backup:restic", "RESTIC_PATH", adb, "restic"},
	} {
		if body := save(t, s, try.check, map[string]string{try.key: try.path}, 400); !strings.Contains(body, try.say) {
			t.Errorf("%s: %s", name, body)
		}
		if value(t, s, try.key) != "" {
			t.Fatalf("%s: непридатний шлях збережено", name)
		}
	}
	save(t, s, "adb", map[string]string{"ADB_PATH": adb}, 200)
	save(t, s, "scrcpy", map[string]string{"SCRCPY_PATH": scrcpy}, 200)
	// A refused replacement leaves the working one, an empty field returns to the automatic search.
	save(t, s, "adb", map[string]string{"ADB_PATH": note}, 400)
	if value(t, s, "ADB_PATH") != adb {
		t.Fatal(value(t, s, "ADB_PATH"))
	}
	save(t, s, "adb", map[string]string{"ADB_PATH": ""}, 200)
}

func TestSingBoxHasToUnderstandOurSettings(t *testing.T) {
	s := connectFarm(t, "")
	box := tool(t, "sing-box", "sing-box.exe")
	save(t, s, "singbox", map[string]string{"SINGBOX_PATH": box}, 200)
	if left, _ := filepath.Glob(filepath.Join(s.opts.Root, "temp", "singbox-*")); len(left) > 0 {
		t.Fatal(left)
	}
}

func TestWhisperModelHasToBeKnown(t *testing.T) {
	s := connectFarm(t, "")
	model := filepath.Join(t.TempDir(), "ggml-large.bin")
	if err := os.WriteFile(model, []byte("weights"), 0o600); err != nil {
		t.Fatal(err)
	}
	if body := save(t, s, "whisper:vulkan", map[string]string{"WHISPER_CPP_MODEL": model}, 400); !strings.Contains(body, "переліку") {
		t.Fatal(body)
	}
	save(t, s, "whisper:vulkan", map[string]string{"WHISPER_BACKEND": config.WhisperBackendVulkan}, 400) // nothing to run it with
	if value(t, s, "WHISPER_BACKEND") != "" {
		t.Fatal(value(t, s, "WHISPER_BACKEND"))
	}
}

func TestProgramsAreFound(t *testing.T) {
	s := connectFarm(t, "")
	adb := tool(t, "platform-tools", "adb.exe")
	sdk := filepath.Join(t.TempDir(), "sdk")
	raw, err := os.ReadFile(adb)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(sdk, "platform-tools"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sdk, "platform-tools", "adb.exe"), raw, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANDROID_HOME", sdk)
	body := post(t, s, "/api/integrations/options", map[string]any{"check": "adb", "field": "ADB_PATH"}, 200)
	var reply struct {
		Field   string
		Options []struct{ Value, Note string }
	}
	if err := json.Unmarshal([]byte(body), &reply); err != nil || reply.Field != "ADB_PATH" {
		t.Fatal(body)
	}
	for _, option := range reply.Options {
		if option.Value == filepath.Join(sdk, "platform-tools", "adb.exe") && option.Note == "Android SDK" {
			return
		}
	}
	t.Fatal(body)
}

func TestHelperIsFoundOnThisComputer(t *testing.T) {
	s := connectFarm(t, "")
	helper := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ping" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"server_uptime":3.2,"version":"1.2.2"}`))
	}))
	defer helper.Close()
	s.prober.Address = func(address string) string { return strings.Replace(address, "http://127.0.0.1:4416", helper.URL, 1) }
	if body := post(t, s, "/api/integrations/options", map[string]any{"check": "bgutil:pot"}, 200); !strings.Contains(body, "http://127.0.0.1:4416") || !strings.Contains(body, "1.2.2") {
		t.Fatal(body)
	}
	helper.Close()
	post(t, s, "/api/integrations/options", map[string]any{"check": "bgutil:pot"}, 422)
}

// The system window is opened by the core, the browser never learns a path by itself.
func TestFileIsPickedInAWindowOfTheSystem(t *testing.T) {
	s := connectFarm(t, "")
	var asked pickAsk
	s.desk.choose = func(_ context.Context, ask pickAsk) (string, error) { asked = ask; return `C:\tools\adb.exe`, nil }
	if body := post(t, s, "/api/integrations/pick", map[string]string{"field": "ADB_PATH"}, 200); !strings.Contains(body, `C:\\tools\\adb.exe`) || asked.Kind != "exe" {
		t.Fatal(body, asked)
	}
	post(t, s, "/api/integrations/pick", map[string]string{"field": "BACKUP_COPY_DIR"}, 200)
	if asked.Kind != "folder" {
		t.Fatal(asked)
	}
	for _, field := range []string{"LLM_API_KEY", "RESTIC_REPOSITORY", "PATH"} {
		post(t, s, "/api/integrations/pick", map[string]string{"field": field}, 400)
	}
	s.desk.choose = func(context.Context, pickAsk) (string, error) { return "", nil }
	if body := post(t, s, "/api/integrations/pick", map[string]string{"field": "ADB_PATH"}, 200); !strings.Contains(body, `"path":""`) {
		t.Fatal(body)
	}
	s.desk.choose = func(context.Context, pickAsk) (string, error) {
		return "", errors.New("вікно не відкрилося")
	}
	post(t, s, "/api/integrations/pick", map[string]string{"field": "ADB_PATH"}, 409)
	if value(t, s, "ADB_PATH") != "" {
		t.Fatal("вибраний файл збережено без кнопки «Зберегти»")
	}
}

func TestDeviceAndDiskHaveForms(t *testing.T) {
	s := connectFarm(t, "")
	for _, name := range []string{"gpu", "disk"} {
		if _, ok := configurableIntegrationKeys[name]; !ok {
			t.Errorf("%s: параметр можна змінити лише у файлі", name)
		}
	}
	save(t, s, "gpu", map[string]string{"HARDWARE_DEVICE": "mps"}, 400) // Apple only
	save(t, s, "gpu", map[string]string{"HARDWARE_DEVICE": "cpu"}, 200)
	save(t, s, "disk", map[string]string{"DISK_MIN_FREE_GB": "0"}, 400)
	save(t, s, "disk", map[string]string{"OUTBOX_RETENTION_DAYS": "0"}, 400)
	save(t, s, "disk", map[string]string{"DISK_MIN_FREE_GB": "20", "OUTBOX_RETENTION_DAYS": "14"}, 200)
}
