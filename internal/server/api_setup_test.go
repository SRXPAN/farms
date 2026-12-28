package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"farms/internal/components"
	"farms/internal/db"
)

// installedCopy turns the farm of a test into one made by Setup: the signed list is here, the parts are not.
func installedCopy(t *testing.T) (*Server, *db.Store, string) {
	t.Helper()
	srv, store, root := newTestServer(t)
	example, err := os.ReadFile(filepath.Join("..", "..", ".env.example"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(srv.opts.EnvPath, []byte(strings.Replace(string(example), "LLM_PROVIDER=gemini", "LLM_PROVIDER=lmstudio", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	program := t.TempDir()
	if err := os.CopyFS(filepath.Join(program, "config"), os.DirFS(filepath.Join("..", "..", "config"))); err != nil {
		t.Fatal(err)
	}
	pack, err := components.ListPack(program, "test")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(pack)
	if err := os.WriteFile(filepath.Join(program, components.PackName), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := components.Sync(program, root, false); err != nil {
		t.Fatal(err)
	}
	srv.openSetup()
	return srv, store, root
}

func TestSetupOfACheckoutIsClosed(t *testing.T) {
	srv, _, _ := newTestServer(t)
	res := do(t, srv.Handler(), "GET", "/api/setup", nil, nil)
	var view setupView
	if err := json.Unmarshal(res.Body.Bytes(), &view); err != nil || view.Managed || !view.Complete || len(view.Parts) != 0 {
		t.Fatal(res.Code, res.Body.String())
	}
	for _, path := range []string{"install", "plan", "cancel", "verify", "encoders"} {
		if res = do(t, srv.Handler(), "POST", "/api/setup/"+path, map[string]any{}, nil); res.Code != http.StatusConflict {
			t.Error(path, res.Code, res.Body.String())
		}
	}
}

func TestSetupShowsTheTermsBeforeTheDownload(t *testing.T) {
	srv, _, root := installedCopy(t)
	res := do(t, srv.Handler(), "GET", "/api/setup", nil, nil)
	var view setupView
	if err := json.Unmarshal(res.Body.Bytes(), &view); err != nil || !view.Managed || view.Complete || view.Release == "" || len(view.PC) < 5 {
		t.Fatal(err, res.Body.String())
	}
	required, voices := []string{}, 0
	for _, p := range view.Parts {
		if p.License == "" || p.LicenseURL == "" || p.SourceURL == "" || p.Download < 1 || p.Unpacked < 1 || p.Condition != components.Absent {
			t.Errorf("умови не показано: %+v", p)
		}
		if p.Required {
			required = append(required, p.ID)
		} else if p.Language != "" {
			voices++
		}
	}
	if len(required) != 5 || voices < 7 {
		t.Fatal(required, voices)
	}
	res = do(t, srv.Handler(), "POST", "/api/setup/plan", map[string]any{"ids": []string{"montage"}}, nil)
	var plan components.Plan
	if err := json.Unmarshal(res.Body.Bytes(), &plan); err != nil || strings.Join(plan.Order, ",") != "python,montage" || plan.Download < 1 {
		t.Fatal(err, res.Body.String())
	}
	for name, body := range map[string]map[string]any{
		"без згоди":     {"ids": required, "release": view.Release},
		"інший перелік": {"ids": required, "accepted": true, "release": "2020.01.01"},
	} {
		if res = do(t, srv.Handler(), "POST", "/api/setup/install", body, nil); res.Code != 400 || !strings.Contains(res.Body.String(), "умови") {
			t.Error(name, res.Code, res.Body.String())
		}
	}
	srv.run.mu.Lock()
	srv.run.running = true
	srv.run.mu.Unlock()
	res = do(t, srv.Handler(), "POST", "/api/setup/install", map[string]any{"ids": required, "accepted": true, "release": view.Release}, nil)
	if res.Code != http.StatusConflict {
		t.Error("заміна програм під час роботи", res.Code, res.Body.String())
	}
	if res = do(t, srv.Handler(), "POST", "/api/setup/verify", map[string]any{}, nil); res.Code != http.StatusConflict {
		t.Error(res.Code, res.Body.String())
	}
	if found, _ := filepath.Glob(filepath.Join(root, "tools", ".components", "downloads", "*")); len(found) != 0 {
		t.Fatal("щось завантажено без згоди", found)
	}
}

func TestAChangedListInstallsNothing(t *testing.T) {
	srv, _, root := installedCopy(t)
	name := filepath.Join(root, "config", "components.json")
	raw, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(strings.Replace(string(raw), "https://", "http://", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	srv.openSetup()
	if res := do(t, srv.Handler(), "GET", "/api/setup", nil, nil); !strings.Contains(res.Body.String(), "не підтверджено підписом") {
		t.Fatal(res.Body.String())
	}
	res := do(t, srv.Handler(), "POST", "/api/setup/install", map[string]any{"ids": []string{"python"}, "accepted": true}, nil)
	if res.Code != http.StatusConflict || !strings.Contains(res.Body.String(), "підписом") {
		t.Fatal(res.Code, res.Body.String())
	}
}

// Before R1 an installed copy accepted the work, spent tokens on the text and then failed with «MP4 у Scout».
func TestWorkWithoutPartsNamesTheMissingOne(t *testing.T) {
	srv, _, root := installedCopy(t)
	res := do(t, srv.Handler(), "POST", "/api/brands", map[string]any{"name": "Мій канал", "slug": "mine", "market_country": "UA", "niche": "Історії", "language": "uk-UA"}, nil)
	var made struct{ ID string }
	_ = json.Unmarshal(res.Body.Bytes(), &made)
	brand := made.ID
	res = do(t, srv.Handler(), "POST", "/api/topics", map[string]any{"brand_id": brand, "query": "Старий маяк", "modifiers": []string{}}, nil)
	made.ID = ""
	_ = json.Unmarshal(res.Body.Bytes(), &made)
	if brand == "" || made.ID == "" {
		t.Fatal(res.Code, res.Body.String())
	}
	start := map[string]any{"count": 1, "draft": false, "genre": "", "duration_preset": "", "show_style": ""}
	missing := func(part string) {
		t.Helper()
		res := do(t, srv.Handler(), "POST", "/api/topics/"+made.ID+"/generate", start, nil)
		if res.Code < 400 || !strings.Contains(res.Body.String(), "Не встановлено компонент «"+part) || !strings.Contains(res.Body.String(), "Встановлення") {
			t.Errorf("%s: %d %s", part, res.Code, res.Body.String())
		}
	}
	t.Setenv("PATH", "")
	missing("FFmpeg")
	put := func(name string) {
		full := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("x"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	put("tools/ffmpeg/ffmpeg.exe")
	put("tools/ffmpeg/ffprobe.exe")
	missing("Перевірка кадрів")
	put("adapters/ingestion/footage_scout/.venv/component.json")
	put("adapters/mutator/tts/.venv/component.json")
	missing("Монтаж")
	put("adapters/renderer/ffmpeg_stable_ts/.venv/component.json")
	t.Setenv("TTS_PROVIDER", "local")
	missing("Голос uk-UA")
}
