package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"farms/internal/config"
	"farms/internal/vault"
)

const marker = "MARKER-key-7f3a9c1e5b"

// services stands in for every service the farm asks about a key and writes down which key came.
type services struct {
	*httptest.Server
	mu    sync.Mutex
	seen  []string
	reply func(r *http.Request, key string) (int, string)
}

func keyOf(r *http.Request) string {
	if token, ok := strings.CutPrefix(r.URL.Path, "/bot"); ok {
		token, _, _ = strings.Cut(token, "/")
		return token
	}
	if key := r.URL.Query().Get("key"); key != "" {
		return key
	}
	return strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
}

func fake(t *testing.T, s *Server, good ...string) *services {
	t.Helper()
	f := &services{}
	f.reply = func(r *http.Request, key string) (int, string) {
		if !slices.Contains(good, key) {
			return 401, `{"ok":false,"error":{"code":190,"message":"bad ` + key + `"}}`
		}
		if strings.HasSuffix(r.URL.Path, "/getUpdates") {
			time.Sleep(10 * time.Millisecond)
			return 200, `{"ok":true,"result":[]}`
		}
		return 200, `{"ok":true,"result":{"username":"farm_bot","id":7},"username":"farm","data":[{"id":"test-model"}],"events":[],"more":false}`
	}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := keyOf(r)
		f.mu.Lock()
		f.seen = append(f.seen, key)
		status, body := f.reply(r, key)
		f.mu.Unlock()
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(f.Close)
	s.prober.Address = func(real string) string {
		for _, host := range []string{"https://commons.wikimedia.org", "https://uk.wikipedia.org", "https://museum.example.org", "https://api.pexels.com", "https://pixabay.com", "https://api.telegram.org", "https://graph.facebook.com", "https://graph.instagram.com", "https://media.example.com", "https://graph.threads.net", "https://go.example.com", "https://hc.example.com"} {
			real = strings.Replace(real, host, f.URL, 1)
		}
		return real
	}
	return f
}

func (f *services) keys() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.seen
	f.seen = nil
	return out
}

func connectFarm(t *testing.T, text string) *Server {
	t.Helper()
	s, _, _ := newTestServer(t)
	for _, key := range config.KnownKeys() {
		if old, ok := os.LookupEnv(key); ok {
			t.Setenv(key, old)
			_ = os.Unsetenv(key)
		}
	}
	base := "HARDWARE_DEVICE=auto\nJITTER_MIN_MINUTES=-5\nJITTER_MAX_MINUTES=5\nHTTP_ADDR=127.0.0.1:8080\nLLM_PROVIDER=lmstudio\nLLM_MODEL=test-model\n"
	if err := os.WriteFile(s.opts.EnvPath, []byte(base+text), 0o600); err != nil {
		t.Fatal(err)
	}
	return s
}

func post(t *testing.T, s *Server, path string, body any, want int) string {
	t.Helper()
	rec := do(t, s.Handler(), "POST", path, body, nil)
	if rec.Code != want {
		t.Fatalf("%s: %d замість %d: %s", path, rec.Code, want, rec.Body)
	}
	return rec.Body.String()
}

func save(t *testing.T, s *Server, check string, values map[string]string, want int) string {
	t.Helper()
	return post(t, s, "/api/integrations", map[string]any{"check": check, "values": values}, want)
}

func value(t *testing.T, s *Server, key string) string {
	t.Helper()
	cfg, err := s.loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	return cfg.Value(key)
}

func TestConnectReplaceDisconnect(t *testing.T) {
	s := connectFarm(t, "")
	f := fake(t, s, "good-key-1", "good-key-2")
	if body := save(t, s, "stocks:pexels", map[string]string{"PEXELS_API_KEY": "wrong-key"}, 422); !strings.Contains(body, `"bad_key"`) || !strings.Contains(body, `"kept":false`) {
		t.Fatal(body)
	}
	if value(t, s, "PEXELS_API_KEY") != "" {
		t.Fatal("хибний ключ збережено")
	}
	if body := save(t, s, "stocks:pexels", map[string]string{"PEXELS_API_KEY": "good-key-1"}, 200); !strings.Contains(body, `"kind":"ok"`) || strings.Contains(body, "good") {
		t.Fatal("ключ видно у відповіді або немає підтвердження", body)
	}
	// A failed replacement leaves the working key, an empty field keeps it as well.
	if body := save(t, s, "stocks:pexels", map[string]string{"PEXELS_API_KEY": "wrong-key"}, 422); !strings.Contains(body, `"kept":true`) {
		t.Fatal(body)
	}
	save(t, s, "stocks:pexels", map[string]string{"PEXELS_API_KEY": ""}, 400)
	f.keys()
	if post(t, s, "/api/integrations/check", map[string]string{"check": "stocks:pexels"}, 200); !slices.Equal(f.keys(), []string{"good-key-1"}) {
		t.Fatal("перевірено не чинний ключ")
	}
	save(t, s, "stocks:pexels", map[string]string{"PEXELS_API_KEY": "good-key-2"}, 200)
	if value(t, s, "PEXELS_API_KEY") != "good-key-2" {
		t.Fatal("заміна не подіяла")
	}
	post(t, s, "/api/integrations/disconnect", map[string]string{"check": "stocks:pexels"}, 200)
	if value(t, s, "PEXELS_API_KEY") != "" {
		t.Fatal("ключ лишився")
	}
	post(t, s, "/api/integrations/check", map[string]string{"check": "stocks:pexels"}, 409)
	var all struct {
		Connections map[string]connectionView `json:"connections"`
	}
	rec := do(t, s.Handler(), "GET", "/api/integrations", nil, nil)
	if json.Unmarshal(rec.Body.Bytes(), &all) != nil || all.Connections["stocks:pexels"].On || len(all.Connections) != len(connectable) {
		t.Fatal(rec.Body)
	}
}

func TestReasonsAreToldApart(t *testing.T) {
	s := connectFarm(t, "")
	f := fake(t, s, marker)
	values := map[string]string{"PIXABAY_API_KEY": marker}
	try := func(status int, body string, want string, code int) {
		t.Helper()
		f.mu.Lock()
		f.reply = func(*http.Request, string) (int, string) { return status, body }
		f.mu.Unlock()
		if got := save(t, s, "stocks:pixabay", values, code); !strings.Contains(got, `"kind":"`+want+`"`) || strings.Contains(got, marker) {
			t.Fatalf("%d: %s", status, got)
		}
	}
	try(400, "[ERROR 400] Invalid or missing API key "+marker, "bad_key", 422)
	try(403, "", "permission", 422)
	try(503, "", "network", 422)
	if value(t, s, "PIXABAY_API_KEY") != "" {
		t.Fatal("невдалий ключ збережено")
	}
	f.Close()
	if got := save(t, s, "stocks:pixabay", values, 422); !strings.Contains(got, `"network"`) || strings.Contains(got, marker) {
		t.Fatal(got)
	}
	// Without the internet the owner may still save, but only on purpose.
	got := post(t, s, "/api/integrations", map[string]any{"check": "stocks:pixabay", "values": values, "force": true}, 200)
	if !strings.Contains(got, `"kind":"network"`) || value(t, s, "PIXABAY_API_KEY") != marker {
		t.Fatal(got)
	}
	f = fake(t, s)
	if got := post(t, s, "/api/integrations", map[string]any{"check": "stocks:pixabay", "values": map[string]string{"PIXABAY_API_KEY": "wrong-key"}, "force": true}, 422); !strings.Contains(got, "bad_key") {
		t.Fatal("хибний ключ не можна зберегти навіть навмисно", got)
	}
	f.reply = func(*http.Request, string) (int, string) { return 429, "" }
	if got := save(t, s, "stocks:pixabay", map[string]string{"PIXABAY_API_KEY": "other-key"}, 200); !strings.Contains(got, `"limit"`) {
		t.Fatal(got)
	}
}

func TestModelConnection(t *testing.T) {
	s := connectFarm(t, "")
	f := fake(t, s, "good-key-1", "good-key-2")
	form := map[string]string{"LLM_PROVIDER": "openai", "LLM_BASE_URL": f.URL + "/v1", "LLM_MODEL": "test-model", "LLM_API_KEY": "good-key-1"}
	save(t, s, "llm", form, 200)
	if body := save(t, s, "llm", map[string]string{"LLM_MODEL": "no-such-model"}, 422); !strings.Contains(body, "no-such-model") {
		t.Fatal(body)
	}
	// The key of one service is not sent to another address.
	f.keys()
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("ключ пішов на іншу адресу")
	}))
	defer other.Close()
	s.prober.Address = nil
	if body := save(t, s, "llm", map[string]string{"LLM_BASE_URL": "https://other.example.com/v1"}, 400); !strings.Contains(body, "введіть") {
		t.Fatal(body)
	}
	if len(f.keys()) != 0 {
		t.Fatal("запит надіслано")
	}
	for key, bad := range map[string]string{"LLM_PROVIDER": "banana", "LLM_MODEL": ""} {
		save(t, s, "llm", map[string]string{key: bad}, 400)
	}
	save(t, s, "whisper:vulkan", map[string]string{"WHISPER_BACKEND": "banana"}, 400)
	save(t, s, "gpu", map[string]string{"HARDWARE_DEVICE": ""}, 400)
	save(t, s, "llm", map[string]string{"PEXELS_API_KEY": "good-key-1"}, 400)
	t.Setenv("LLM_API_KEY", "")
	if body := save(t, s, "llm", map[string]string{"LLM_API_KEY": "good-key-2"}, 400); !strings.Contains(body, "змінна середовища") {
		t.Fatal(body)
	}
	if body := do(t, s.Handler(), "GET", "/api/integrations?check=llm", nil, nil).Body.String(); !strings.Contains(body, `"fixed":true`) {
		t.Fatal(body)
	}
}

func TestMetaSharesOneKey(t *testing.T) {
	s := connectFarm(t, "")
	fake(t, s, "meta-key-1")
	if body := save(t, s, "meta:instagram", map[string]string{"META_ACCESS_TOKEN": "meta-key-1", "IG_USER_ID": "178", "META_MEDIA_BASE_URL": "https://media.example.com"}, 200); !strings.Contains(body, "@farm") {
		t.Fatal(body)
	}
	save(t, s, "meta:threads", map[string]string{"THREADS_USER_ID": "26"}, 200)
	post(t, s, "/api/integrations/disconnect", map[string]string{"check": "meta:instagram"}, 200)
	if value(t, s, "META_ACCESS_TOKEN") == "" || value(t, s, "IG_USER_ID") != "" {
		t.Fatal("Threads втратив ключ")
	}
	post(t, s, "/api/integrations/disconnect", map[string]string{"check": "meta:threads"}, 200)
	if value(t, s, "META_ACCESS_TOKEN") != "" {
		t.Fatal("ключ лишився без власника")
	}
}

// A new key is taken by the running bot at once, a removed one is never sent again. There is no restart in between.
func TestRunningBotFollowsTheConnection(t *testing.T) {
	s := connectFarm(t, "")
	one, two := "111:token-one", "222:token-two"
	f := fake(t, s, one, two)
	s.bot.At(f.URL)
	ctx, cancel := context.WithCancel(context.Background())
	stop := s.startMaintenance(ctx)
	defer func() { cancel(); stop() }()
	wait := func(what string, ok func([]string) bool) {
		t.Helper()
		var all []string
		for until := time.Now().Add(8 * time.Second); time.Now().Before(until); time.Sleep(20 * time.Millisecond) {
			if all = append(all, f.keys()...); ok(all) {
				return
			}
		}
		t.Fatal(what, len(all))
	}
	save(t, s, "telegram", map[string]string{"TELEGRAM_BOT_TOKEN": one, "TELEGRAM_CHAT_ID": "77"}, 200)
	wait("бот не почав із першим ключем", func(all []string) bool { return len(all) > 4 && all[len(all)-1] == one })
	save(t, s, "telegram", map[string]string{"TELEGRAM_BOT_TOKEN": "333:bad"}, 422)
	wait("після невдалої заміни бот мав лишитися з першим", func(all []string) bool { return len(all) > 1 && all[len(all)-1] == one })
	save(t, s, "telegram", map[string]string{"TELEGRAM_BOT_TOKEN": two}, 200)
	f.keys()
	wait("бот не перейшов на другий ключ", func(all []string) bool { return len(all) > 1 && !slices.Contains(all[1:], one) })
	post(t, s, "/api/integrations/disconnect", map[string]string{"check": "telegram"}, 200)
	time.Sleep(50 * time.Millisecond)
	f.keys()
	s.bot.Notify(ctx, "disk", "мало місця", "")
	time.Sleep(700 * time.Millisecond)
	if late := f.keys(); len(late) != 0 || s.bot.Status() != "вимкнено" {
		t.Fatal("після від’єднання надіслано запитів:", len(late))
	}
}

func TestVaultFromTheWindow(t *testing.T) {
	if !vault.Supported {
		t.Skip()
	}
	s := connectFarm(t, "PEXELS_API_KEY="+marker+"\n")
	if body := do(t, s.Handler(), "GET", "/api/integrations", nil, nil).Body.String(); !strings.Contains(body, `"open":1`) || strings.Contains(body, marker) {
		t.Fatal(body)
	}
	if body := post(t, s, "/api/vault", map[string]string{"action": "protect"}, 200); !strings.Contains(body, `"open":0`) || !strings.Contains(body, `"moved":1`) {
		t.Fatal(body)
	}
	if raw, _ := os.ReadFile(s.opts.EnvPath); strings.Contains(string(raw), marker) || value(t, s, "PEXELS_API_KEY") != marker {
		t.Fatal("перенесення неповне")
	}
	post(t, s, "/api/vault", map[string]string{"action": "start-over"}, 409)
	post(t, s, "/api/vault", map[string]string{"action": "unprotect"}, 200)
	if raw, _ := os.ReadFile(s.opts.EnvPath); !strings.Contains(string(raw), marker) || vault.Exists(s.opts.EnvPath) {
		t.Fatal("відкат не повернув ключ")
	}
	post(t, s, "/api/vault", map[string]string{"action": "?"}, 409)
}

// The marker is entered as every secret there is. It may appear neither in an answer, an error, the stream, the
// database, a backup, the logs nor anywhere in the folder of the farm.
func TestMarkerIsNowhere(t *testing.T) {
	if !vault.Supported {
		t.Skip()
	}
	s := connectFarm(t, "")
	f := fake(t, s)
	f.reply = func(r *http.Request, key string) (int, string) { return 401, "no " + key + " " + r.URL.String() }
	var said strings.Builder
	ask := func(method, path string, body any) {
		rec := do(t, s.Handler(), method, path, body, nil)
		said.WriteString(rec.Body.String())
	}
	forms := map[string]map[string]string{
		"llm":           {"LLM_PROVIDER": "openai", "LLM_BASE_URL": f.URL + "/v1", "LLM_API_KEY": marker},
		"stocks:pexels": {"PEXELS_API_KEY": marker}, "stocks:pixabay": {"PIXABAY_API_KEY": marker},
		"telegram": {"TELEGRAM_BOT_TOKEN": "1:" + marker, "TELEGRAM_CHAT_ID": "77"}, "meta:instagram": {"META_ACCESS_TOKEN": marker, "IG_USER_ID": "17"},
		"tracker":      {"TRACKER_ORIGIN": "https://go.example.com", "TRACKER_PULL_TOKEN": marker + marker, "TRACKER_SIGNING_SECRET": marker + "-" + marker},
		"healthchecks": {"HEALTHCHECKS_CYCLE_URL": "https://hc.example.com/" + marker}, "research": {"RESEARCH_CONTACT": marker + "@example.com"},
		"backup:sync": {"BACKUP_SYNC_CMD": `echo "` + marker + `"`}, "backup:restic": {"RESTIC_REPOSITORY": "s3:" + marker, "RESTIC_PASSWORD_FILE": `C:\none`},
		"proxy:PROXY_US_1": {"PROXY_US_1": "http://user:" + marker + "@127.0.0.1:9"},
	}
	for check, values := range forms {
		ask("POST", "/api/integrations", map[string]any{"check": check, "values": values})
		ask("POST", "/api/integrations", map[string]any{"check": check, "values": values, "force": true})
		if err := config.Save(s.opts.EnvPath, values); err != nil { // the service refused it, the owner had it from before
			t.Fatal(err)
		}
		ask("GET", "/api/integrations?check="+check, nil)
		ask("POST", "/api/integrations/check", map[string]string{"check": check})
		ask("GET", "/api/doctor?check="+check, nil)
	}
	for _, path := range []string{"/api/integrations", "/api/info", "/api/maintenance", "/api/missions", "/api/proxies", "/api/doctor", "/api/run", "/api/zero-touch"} {
		ask("GET", path, nil)
	}
	ask("POST", "/api/backup", map[string]string{})
	ask("POST", "/api/run", map[string]any{})
	s.feed.add("error", "запит до "+marker+" не вдався")
	items, _ := s.feed.after(0)
	for _, item := range items {
		said.WriteString(item.Message)
	}
	if i := strings.Index(said.String(), marker); i >= 0 {
		t.Fatal("ключ у відповіді:", said.String()[max(0, i-200):min(said.Len(), i+80)])
	}
	if err := vault.ShareWithService(s.opts.EnvPath, true); err != nil {
		t.Fatal(err)
	}
	ask("POST", "/api/integrations/disconnect", map[string]string{"check": "llm"})
	count := 0
	err := filepath.WalkDir(s.opts.Root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := os.ReadFile(path)
		if count++; err == nil && strings.Contains(string(raw), marker) {
			t.Errorf("ключ у файлі %s", path)
		}
		return nil
	})
	if err != nil || count < 4 {
		t.Fatal(count, err)
	}
}

func configSave(s *Server, values map[string]string) error {
	return config.Save(s.opts.EnvPath, values)
}
