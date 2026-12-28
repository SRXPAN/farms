package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"farms/internal/vault"
)

const marker = "MARKER-secret-value-4242"

func farm(t *testing.T, text string) string {
	t.Helper()
	if !vault.Supported {
		t.Skip("захищене сховище є лише у Windows")
	}
	for _, key := range KnownKeys() {
		if old, ok := os.LookupEnv(key); ok {
			t.Setenv(key, old)
			_ = os.Unsetenv(key)
		}
	}
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func read(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// Nothing in the folder of the farm may show the marker.
func nowhere(t *testing.T, env, secret string) {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(filepath.Dir(env), "*"))
	hidden, _ := filepath.Glob(filepath.Join(filepath.Dir(env), ".*"))
	for _, name := range append(files, hidden...) {
		if strings.Contains(read(t, name), secret) {
			t.Fatalf("%s показує ключ", filepath.Base(name))
		}
	}
}

func load(t *testing.T, env string) Config {
	t.Helper()
	cfg, err := Load(env)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestSaveKeepsSecretsOutOfEnv(t *testing.T) {
	env := farm(t, "# власний коментар\r\nLLM_PROVIDER=openai\r\nPEXELS_API_KEY=\r\n")
	if err := Save(env, map[string]string{"PEXELS_API_KEY": marker, "TRACKER_ORIGIN": "https://go.example.com", "WHISPER_CPP_PATH": `C:\Мої теки #1\it's.exe`,
		"BACKUP_SYNC_CMD": `"C:\Program Files\rclone.exe" copy "%FACTORY_BACKUP_FILE%"`}); err != nil {
		t.Fatal(err)
	}
	nowhere(t, env, marker)
	cfg := load(t, env)
	if cfg.Value("PEXELS_API_KEY") != marker || cfg.Source("PEXELS_API_KEY") != SourceVault || cfg.Source("TRACKER_ORIGIN") != SourceFile {
		t.Fatal(cfg.Value("PEXELS_API_KEY"), cfg.Source("PEXELS_API_KEY"), cfg.Source("TRACKER_ORIGIN"))
	}
	if cfg.Value("WHISPER_CPP_PATH") != `C:\Мої теки #1\it's.exe` || !strings.HasPrefix(cfg.Value("BACKUP_SYNC_CMD"), `"C:\Program`) {
		t.Fatal(cfg.Value("WHISPER_CPP_PATH"), cfg.Value("BACKUP_SYNC_CMD"))
	}
	if text := read(t, env); !strings.HasPrefix(text, "# власний коментар\r\n") || strings.Contains(strings.ReplaceAll(text, "\r\n", ""), "\n") {
		t.Fatalf("рядки файла змінено: %q", text)
	}
	if err := Save(env, map[string]string{"PEXELS_API_KEY": ""}); err != nil {
		t.Fatal(err)
	}
	if cfg = load(t, env); cfg.Value("PEXELS_API_KEY") != "" || cfg.Source("PEXELS_API_KEY") != "" || cfg.Value("BACKUP_SYNC_CMD") == "" {
		t.Fatal("видалення зачепило не той ключ")
	}
	t.Setenv("PEXELS_API_KEY", "")
	if err := Save(env, map[string]string{"PEXELS_API_KEY": marker}); !errors.Is(err, ErrFixedByProcess) {
		t.Fatal(err)
	}
}

func TestProtectAndBack(t *testing.T) {
	text := "LLM_PROVIDER=openai\nLLM_API_KEY='" + marker + "'\nexport TELEGRAM_BOT_TOKEN=1:" + marker + "\n# PIXABAY_API_KEY=" + marker +
		"\n# PROXY_YT_1=http://user:pass@host:port\nPROXY_YT_1=http://a:" + marker + "@10.0.0.1:80\nTRACKER_ORIGIN=https://go.example.com\n"
	env := farm(t, text)
	if err := os.WriteFile(env+".bak", []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	before := load(t, env)
	if got := strings.Join(before.OpenSecrets(), " "); got != "LLM_API_KEY PROXY_YT_1 TELEGRAM_BOT_TOKEN" {
		t.Fatal(got)
	}
	moved, err := Protect(env)
	if err != nil || len(moved) != 3 {
		t.Fatal(moved, err)
	}
	nowhere(t, env, marker)
	after := load(t, env)
	for _, key := range []string{"LLM_API_KEY", "PROXY_YT_1", "TELEGRAM_BOT_TOKEN", "TRACKER_ORIGIN", "LLM_PROVIDER"} {
		if after.Value(key) != before.Value(key) {
			t.Fatalf("%s змінилося", key)
		}
	}
	if len(after.OpenSecrets()) != 0 || !strings.Contains(read(t, env), "user:pass@host") {
		t.Fatal("лишилися відкриті ключі або зник приклад")
	}
	if moved, err = Protect(env); err != nil || len(moved) != 0 {
		t.Fatal("повтор", moved, err)
	}
	// A key typed by hand afterwards is in force and is reported.
	if err := os.WriteFile(env, []byte(read(t, env)+"LLM_API_KEY=typed-by-hand\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if cfg := load(t, env); cfg.LLMAPIKey != "typed-by-hand" || len(cfg.OpenSecrets()) != 1 {
		t.Fatal(cfg.LLMAPIKey)
	}
	back, err := Unprotect(env)
	if err != nil || len(back) != 2 || vault.Exists(env) {
		t.Fatal(back, err)
	}
	if cfg := load(t, env); cfg.LLMAPIKey != "typed-by-hand" || cfg.TelegramBotToken != "1:"+marker {
		t.Fatal("повернення втратило ключі")
	}
}

func TestProtectUndoesAFailure(t *testing.T) {
	text := "LLM_API_KEY=" + marker + "\nPEXELS_API_KEY=second-key\n"
	env := farm(t, text)
	// Another part of the program holds .env open without letting anybody replace it.
	hold, err := os.Open(env)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Protect(env); err == nil {
		t.Fatal("очікувалась помилка")
	}
	_ = hold.Close()
	if read(t, env) != text || vault.Exists(env) {
		t.Fatal("відкат неповний")
	}
	if _, err := Protect(env); err != nil {
		t.Fatal("повтор після збою:", err)
	}
	nowhere(t, env, marker)
}

func TestKeysOfAnotherUser(t *testing.T) {
	env := farm(t, "PEXELS_API_KEY="+marker+"\n")
	if _, err := Protect(env); err != nil {
		t.Fatal(err)
	}
	// The same shape, sealed by a key this account does not have.
	raw := []byte(read(t, vault.Path(env)))
	i := strings.LastIndex(string(raw), `"data":"`) + 60
	raw[i] ^= 1
	if err := os.WriteFile(vault.Path(env), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := load(t, env)
	if cfg.VaultError() == nil || cfg.Value("PEXELS_API_KEY") != "" {
		t.Fatal("чужі ключі не помічено")
	}
	found := false
	for _, err := range cfg.Validate() {
		found = found || strings.Contains(err.Error(), "захищені ключі")
	}
	if !found {
		t.Fatal("Doctor не дізнається причину")
	}
	if err := Save(env, map[string]string{"PEXELS_API_KEY": "new"}); err == nil || read(t, vault.Path(env)) != string(raw) {
		t.Fatal("чужий файл перезаписано", err)
	}
	if err := vault.SetAside(env); err != nil {
		t.Fatal(err)
	}
	if err := Save(env, map[string]string{"PEXELS_API_KEY": "new"}); err != nil || load(t, env).Value("PEXELS_API_KEY") != "new" {
		t.Fatal(err)
	}
	if old, _ := filepath.Glob(vault.Path(env) + "-*"); len(old) != 1 {
		t.Fatal("чужий файл зник")
	}
}

func TestServiceCopy(t *testing.T) {
	env := farm(t, "")
	if err := Save(env, map[string]string{"PEXELS_API_KEY": marker}); err != nil {
		t.Fatal(err)
	}
	if err := vault.ShareWithService(env, true); err != nil {
		t.Fatal(err)
	}
	nowhere(t, env, marker)
	if err := Save(env, map[string]string{"PEXELS_API_KEY": "second"}); err != nil {
		t.Fatal(err)
	}
	// The service cannot open the personal file and reads its own.
	if err := os.WriteFile(vault.Path(env), []byte(`{"version":1,"scope":"user","owner":"S-1-5-21-1","data":"AAAA"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if cfg := load(t, env); cfg.Value("PEXELS_API_KEY") != "second" || cfg.VaultError() != nil {
		t.Fatal("копія служби застаріла", cfg.VaultError())
	}
	if err := vault.ShareWithService(env, false); err != nil || vault.HasService(env) {
		t.Fatal(err)
	}
	if load(t, env).VaultError() == nil {
		t.Fatal("після вимкнення копії ключі не мають відкриватися")
	}
}

func TestLiveSecret(t *testing.T) {
	env := farm(t, "LLM_PROVIDER=openai\nLLM_BASE_URL=http://127.0.0.1:9/v1\nLLM_API_KEY=first\nTRACKER_ORIGIN=https://a.example\nTRACKER_PULL_TOKEN=one\n")
	old := load(t, env)
	set := func(changes map[string]string) {
		if err := Save(env, changes); err != nil {
			t.Fatal(err)
		}
	}
	set(map[string]string{"LLM_API_KEY": "second"})
	if ep, err := old.LiveLLM(old.PrimaryLLM()); err != nil || ep.APIKey != "second" {
		t.Fatal(ep.APIKey, err)
	}
	set(map[string]string{"LLM_BASE_URL": "http://127.0.0.1:10/v1"})
	if ep, err := old.LiveLLM(old.PrimaryLLM()); !errors.Is(err, ErrChanged) || ep.APIKey == "second" {
		t.Fatal("новий ключ пішов би на стару адресу", err)
	}
	set(map[string]string{"LLM_BASE_URL": "http://127.0.0.1:9/v1", "LLM_API_KEY": ""})
	if _, err := old.LiveLLM(old.PrimaryLLM()); !errors.Is(err, ErrDisconnected) {
		t.Fatal(err)
	}
	if v, err := old.LiveSecret("TRACKER_PULL_TOKEN", "TRACKER_ORIGIN"); err != nil || v != "one" {
		t.Fatal(v, err)
	}
	set(map[string]string{"TRACKER_PULL_TOKEN": "two", "TRACKER_ORIGIN": "https://b.example"})
	if _, err := old.LiveSecret("TRACKER_PULL_TOKEN", "TRACKER_ORIGIN"); !errors.Is(err, ErrChanged) {
		t.Fatal(err)
	}
}

func TestSaveWhileReading(t *testing.T) {
	env := farm(t, "LLM_PROVIDER=openai\nLLM_API_KEY=key-0\n")
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				if cfg, err := Load(env); err != nil || cfg.VaultError() != nil || !strings.HasPrefix(cfg.LLMAPIKey, "key-") {
					t.Errorf("читання під час запису: %v %v %q", err, cfg.VaultError(), cfg.LLMAPIKey)
					return
				}
			}
		}()
	}
	for i := range 25 {
		key := "PEXELS_API_KEY"
		if i%2 == 0 {
			key = "LLM_API_KEY"
		}
		if err := Save(env, map[string]string{key: "key-" + strings.Repeat("x", i+1)}); err != nil {
			t.Error(err)
			break
		}
	}
	close(stop)
	wg.Wait()
}

func TestUnknownNames(t *testing.T) {
	cfg := load(t, farm(t, "PEXELS_API_KEI=x\nPROXY_US_1=http://a:b@h:1\nMY_OWN_THING=1\n"))
	got := cfg.Unknown()
	if len(got) != 2 || got["PEXELS_API_KEI"] != "PEXELS_API_KEY" || got["MY_OWN_THING"] != "" {
		t.Fatal(got)
	}
}
