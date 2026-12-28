package server

import (
	"errors"
	"net/http"
	"slices"
	"strings"

	"farms/internal/config"
	"farms/internal/doctor"
	"farms/internal/vault"
)

type fieldChoice struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type integrationFieldMeta struct {
	Label       string
	Secret      bool
	Placeholder string
	Choices     []fieldChoice
	Advanced    bool // needed rarely, the form folds it
}

func choices(pairs ...string) []fieldChoice {
	out := make([]fieldChoice, 0, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, fieldChoice{pairs[i], pairs[i+1]})
	}
	return out
}

var integrationFieldSpecs = map[string]integrationFieldMeta{
	"LLM_PROVIDER": {Label: "Сервіс", Choices: choices(config.ProviderGemini, "Google Gemini", config.ProviderOpenAI, "OpenAI або сумісний", config.ProviderLMStudio, "LM Studio на цьому ПК", config.ProviderOllama, "Ollama на цьому ПК")},
	"LLM_API_KEY":  {Label: "Ключ", Secret: true, Placeholder: "Вставте ключ"},
	"LLM_MODEL":    {Label: "Назва моделі", Placeholder: "gemini-2.5-flash"},
	"LLM_BASE_URL": {Label: "Адреса сервера", Placeholder: "Порожньо: стандартна адреса сервісу", Advanced: true},

	"LLM_ROUTING_MODE":   {Label: "Запасна модель", Choices: choices(config.RoutingSingle, "Вимкнено", config.RoutingHybrid, "Увімкнено")},
	"LOCAL_LLM_MODEL":    {Label: "Назва моделі в LM Studio", Placeholder: "qwen/qwen3.5-9b"},
	"LOCAL_LLM_BASE_URL": {Label: "Адреса LM Studio", Placeholder: "http://127.0.0.1:1234/v1", Advanced: true},

	"PEXELS_API_KEY":         {Label: "Ключ", Secret: true, Placeholder: "Вставте ключ"},
	"PIXABAY_API_KEY":        {Label: "Ключ", Secret: true, Placeholder: "Вставте ключ"},
	"YTDLP_POT_PROVIDER_URL": {Label: "Адреса помічника", Placeholder: "http://127.0.0.1:4416"},

	"TRACKER_ORIGIN":         {Label: "Адреса трекера", Placeholder: "https://go.example.com"},
	"TRACKER_PULL_TOKEN":     {Label: "Ключ читання переходів", Secret: true, Placeholder: "32–256 символів"},
	"TRACKER_SIGNING_SECRET": {Label: "Ключ підпису посилань", Secret: true, Placeholder: "Інший, 32–256 символів"},
	"TRACKER_APPEND_CAPTION": {Label: "Додавати посилання до підпису", Choices: choices("false", "Ні", "true", "Так"), Advanced: true},

	"META_ACCESS_TOKEN":   {Label: "Ключ доступу", Secret: true, Placeholder: "Вставте ключ"},
	"IG_USER_ID":          {Label: "Номер акаунта Instagram", Placeholder: "1784140..."},
	"THREADS_USER_ID":     {Label: "Номер акаунта Threads", Placeholder: "261..."},
	"META_MEDIA_BASE_URL": {Label: "Адреса вашого сховища відео", Placeholder: "https://media.example.com", Advanced: true},

	"TELEGRAM_BOT_TOKEN":        {Label: "Ключ бота", Secret: true, Placeholder: "123456:ABC..."},
	"TELEGRAM_CHAT_ID":          {Label: "Номер чату", Placeholder: "123456789"},
	"TELEGRAM_QUIET_MODE":       {Label: "Сповіщення", Choices: choices("false", "Усі одразу", "true", "Лише важливі, решта у звіті")},
	"TELEGRAM_DIGEST_HOUR":      {Label: "Година щоденного звіту", Placeholder: "21"},
	"TELEGRAM_ALLOWED_USER_IDS": {Label: "Хто ще може керувати (номери через кому)", Placeholder: "Порожньо: лише ви", Advanced: true},

	"BACKUP_SYNC_CMD":         {Label: "Команда зовнішньої копії", Secret: true, Placeholder: "rclone copy ..."},
	"RESTIC_REPOSITORY":       {Label: "Сховище restic", Secret: true, Placeholder: "D:\\backups\\farm або s3:..."},
	"RESTIC_PASSWORD_FILE":    {Label: "Файл пароля restic", Placeholder: "C:\\secrets\\restic.pass"},
	"HEALTHCHECKS_CYCLE_URL":  {Label: "Адреса перевірки «ферма працює»", Secret: true, Placeholder: "https://hc-ping.com/..."},
	"HEALTHCHECKS_BACKUP_URL": {Label: "Адреса перевірки «копію зроблено»", Secret: true, Placeholder: "https://hc-ping.com/..."},

	"RESEARCH_PRIMARY": {Label: "Першоджерела (сайти через кому)", Placeholder: "city.example.org, gov.example"},
	"RESEARCH_NEWS":    {Label: "Новинні сайти", Placeholder: "news.example.com"},
	"RESEARCH_DOMAINS": {Label: "Довідкові сайти", Placeholder: "museum.example.org"},
	"RESEARCH_CONTACT": {Label: "Ваша пошта для пошуку у Вікіпедії", Secret: true, Placeholder: "name@example.com"},

	"WHISPER_BACKEND":   {Label: "Рушій розпізнавання", Choices: choices(config.WhisperBackendFasterWhisper, "Звичайний", config.WhisperBackendVulkan, "На відеокарті (Vulkan)")},
	"WHISPER_CPP_PATH":  {Label: "Шлях до whisper-cli.exe", Placeholder: "tools\\whisper-cpp\\whisper-cli.exe"},
	"WHISPER_CPP_MODEL": {Label: "Шлях до моделі", Placeholder: "tools\\models\\whisper\\ggml-small.bin"},
	"ADB_PATH":          {Label: "Шлях до adb.exe", Placeholder: "adb або C:\\platform-tools\\adb.exe"},
	"SCRCPY_PATH":       {Label: "Шлях до scrcpy.exe", Placeholder: "scrcpy або шлях до .exe"},
	"SINGBOX_PATH":      {Label: "Шлях до sing-box.exe", Placeholder: "tools\\sing-box\\sing-box.exe"},
	"HARDWARE_DEVICE":   {Label: "Пристрій прискорення", Choices: choices("auto", "Автоматично", "cpu", "Процесор", "cuda", "NVIDIA", "mps", "Apple")},
	"DISK_MIN_FREE_GB":  {Label: "Поріг вільного місця (ГБ)", Placeholder: "15"},
	"TTS_PROVIDER":      {Label: "Озвучка", Choices: choices("auto", "Автоматично", "edge", "Edge через інтернет", "local", "Лише на цьому ПК")},
}

const proxyModule = "proxy:"

// moduleKeys returns the fields of one connection. A proxy is a connection of its own, named by the owner.
func moduleKeys(check string) ([]string, bool) {
	if name, ok := strings.CutPrefix(check, proxyModule); ok {
		return []string{name}, config.IsProxyKey(name)
	}
	keys, ok := integrationKeys[check]
	return keys, ok
}

func fieldMeta(key string) (integrationFieldMeta, bool) {
	if config.IsProxyKey(key) {
		return integrationFieldMeta{Label: "Адреса проксі", Secret: true, Placeholder: "socks5://логін:пароль@адреса:порт"}, true
	}
	meta, ok := integrationFieldSpecs[key]
	return meta, ok
}

// integrationKeyState never carries a secret, not even a part of it: only whether it is there.
type integrationKeyState struct {
	Key         string        `json:"key"`
	Label       string        `json:"label"`
	Set         bool          `json:"set"`
	Secret      bool          `json:"secret"`
	Value       string        `json:"value"`
	Placeholder string        `json:"placeholder"`
	Choices     []fieldChoice `json:"choices,omitempty"`
	Advanced    bool          `json:"advanced,omitempty"`
	Fixed       bool          `json:"fixed,omitempty"` // a variable of Windows decides, the form cannot change it
}

func (s *Server) integrationRoutes() {
	s.mux.HandleFunc("GET /api/integrations", s.handleIntegrationsGet)
	s.mux.HandleFunc("POST /api/integrations", s.handleIntegrationsSave)
	s.mux.HandleFunc("POST /api/integrations/check", s.handleIntegrationsCheck)
	s.mux.HandleFunc("POST /api/integrations/disconnect", s.handleIntegrationsDisconnect)
	s.mux.HandleFunc("POST /api/vault", s.handleVault)
}

func buildIntegrationStates(cfg config.Config, keys []string) []integrationKeyState {
	out := make([]integrationKeyState, 0, len(keys))
	for _, key := range keys {
		meta, ok := fieldMeta(key)
		if !ok {
			continue
		}
		value := strings.TrimSpace(cfg.Value(key))
		row := integrationKeyState{Key: key, Label: meta.Label, Set: value != "", Secret: meta.Secret, Placeholder: meta.Placeholder,
			Choices: meta.Choices, Advanced: meta.Advanced, Fixed: config.FixedByProcess(key)}
		if key == "LLM_BASE_URL" && value == config.DefaultLLMBaseURL(cfg.LLMProvider) {
			value = "" // the default follows the service, it is not a choice
		}
		if !meta.Secret {
			row.Value = value
		}
		out = append(out, row)
	}
	return out
}

type vaultView struct {
	Supported bool   `json:"supported"`
	Used      bool   `json:"used"`
	Closed    string `json:"closed,omitempty"` // why the keys cannot be opened
	Damaged   bool   `json:"damaged,omitempty"`
	Open      int    `json:"open"`    // secrets that still lie in .env as plain text
	Service   bool   `json:"service"` // a background service may read the keys
}

func (s *Server) vaultView(cfg config.Config) vaultView {
	v := vaultView{Supported: vault.Supported, Used: vault.Exists(s.opts.EnvPath), Open: len(cfg.OpenSecrets()), Service: vault.HasService(s.opts.EnvPath)}
	if err := cfg.VaultError(); err != nil {
		v.Closed, v.Damaged = err.Error(), errors.Is(err, vault.ErrDamaged)
	}
	return v
}

// GET without ?check= returns the state of every connection, with it the fields of one form as well.
func (s *Server) handleIntegrationsGet(w http.ResponseWriter, r *http.Request) {
	check := strings.TrimSpace(r.URL.Query().Get("check"))
	cfg, _ := s.loadConfig()
	out := map[string]any{"vault": s.vaultView(cfg)}
	if check != "" {
		keys, ok := moduleKeys(check)
		if !ok {
			writeErr(w, http.StatusBadRequest, errUnknownModule)
			return
		}
		out["check"], out["fields"], out["connection"] = check, buildIntegrationStates(cfg, keys), s.connection(r.Context(), cfg, check)
		writeJSON(w, http.StatusOK, out)
		return
	}
	all := map[string]connectionView{}
	for module := range connectable {
		all[module] = s.connection(r.Context(), cfg, module)
	}
	proxies := []string{}
	for _, key := range s.configuredProxyKeys() {
		all[proxyModule+key] = s.connection(r.Context(), cfg, proxyModule+key)
		proxies = append(proxies, key)
	}
	slices.Sort(proxies)
	out["connections"], out["proxies"] = all, proxies
	writeJSON(w, http.StatusOK, out)
}

// withConnections puts the last answers of the services into a full Doctor run, which only looks at the form of a key.
func (s *Server) withConnections(r *http.Request, checks []doctor.Check) []doctor.Check {
	cfg, err := s.loadConfig()
	if err != nil {
		return checks
	}
	for i, c := range checks {
		if _, ok := connectable[c.Name]; !ok || c.Name == "llm" || c.Status == doctor.StatusSKIP || c.Status == doctor.StatusFAIL {
			continue
		}
		if known := s.connection(r.Context(), cfg, c.Name); known.Kind != "" {
			checks[i] = known.check(c.Name)
		}
	}
	return checks
}
