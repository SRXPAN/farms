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
	Advanced    bool   // needed rarely, the form folds it
	Find        string // the name of the button that looks for the values, see chooser
	Pick        string // exe, file or folder: a window of Windows may fill it
}

func choices(pairs ...string) []fieldChoice {
	out := make([]fieldChoice, 0, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, fieldChoice{pairs[i], pairs[i+1]})
	}
	return out
}

const findOnPC = "Знайти на комп’ютері"

var integrationFieldSpecs = map[string]integrationFieldMeta{
	"LLM_PROVIDER": {Label: "Сервіс", Choices: choices(config.ProviderGemini, "Google Gemini", config.ProviderOpenAI, "OpenAI або сумісний", config.ProviderLMStudio, "LM Studio на цьому ПК", config.ProviderOllama, "Ollama на цьому ПК")},
	"LLM_API_KEY":  {Label: "Ключ", Secret: true, Placeholder: "Вставте ключ"},
	"LLM_MODEL":    {Label: "Назва моделі", Placeholder: "gemini-2.5-flash", Find: "Показати моделі"},
	"LLM_BASE_URL": {Label: "Адреса сервера", Placeholder: "Порожньо: стандартна адреса сервісу", Advanced: true},

	"LLM_ROUTING_MODE":   {Label: "Запасна модель", Choices: choices(config.RoutingSingle, "Вимкнено", config.RoutingHybrid, "Увімкнено")},
	"LOCAL_LLM_MODEL":    {Label: "Назва моделі в LM Studio", Placeholder: "qwen/qwen3.5-9b", Find: "Показати моделі"},
	"LOCAL_LLM_BASE_URL": {Label: "Адреса LM Studio", Placeholder: "http://127.0.0.1:1234/v1", Advanced: true},

	"LLM_PAID_FALLBACK": {Label: "Якщо LM Studio не відповідає", Choices: choices("false", "Чекати на нього", "true", "Дозволити платну модель")},

	"LLM_INPUT_USD_PER_MILLION":  {Label: "Ціна запиту, $ за мільйон токенів", Placeholder: "0.30"},
	"LLM_OUTPUT_USD_PER_MILLION": {Label: "Ціна відповіді, $ за мільйон токенів", Placeholder: "2.50"},
	"LLM_MONTHLY_CAP_USD":        {Label: "Межа на місяць, $", Placeholder: "Порожньо: без межі в доларах"},
	"LLM_DAILY_TOKEN_LIMIT":      {Label: "Межа на добу, токенів", Placeholder: "500000"},
	"LLM_VIDEO_TOKEN_LIMIT":      {Label: "Межа на одне відео, токенів", Placeholder: "96000"},

	"PEXELS_API_KEY":         {Label: "Ключ", Secret: true, Placeholder: "Вставте ключ"},
	"PIXABAY_API_KEY":        {Label: "Ключ", Secret: true, Placeholder: "Вставте ключ"},
	falKey:                   {Label: "Ключ", Secret: true, Placeholder: "Вставте ключ"},
	"YTDLP_POT_PROVIDER_URL": {Label: "Адреса помічника", Placeholder: "http://127.0.0.1:4416", Find: "Знайти помічника"},

	"TRACKER_ORIGIN":         {Label: "Адреса трекера", Placeholder: "https://go.example.com"},
	"TRACKER_PULL_TOKEN":     {Label: "Ключ читання переходів", Secret: true, Placeholder: "32–256 символів"},
	"TRACKER_SIGNING_SECRET": {Label: "Ключ підпису посилань", Secret: true, Placeholder: "Інший, 32–256 символів"},
	"TRACKER_APPEND_CAPTION": {Label: "Додавати посилання до підпису", Choices: choices("false", "Ні", "true", "Так"), Advanced: true},

	"META_ACCESS_TOKEN":    {Label: "Ключ доступу", Secret: true, Placeholder: "Вставте ключ"},
	"IG_USER_ID":           {Label: "Акаунт Instagram", Placeholder: "Програма знайде номер сама", Find: "Знайти акаунт"},
	"IG_LOGIN":             {Label: "Як створено ключ", Choices: choices("facebook", "Через сторінку Facebook", "instagram", "Через вхід Instagram"), Advanced: true},
	"THREADS_ACCESS_TOKEN": {Label: "Ключ Threads", Secret: true, Placeholder: "Вставте ключ"},
	"THREADS_USER_ID":      {Label: "Акаунт Threads", Placeholder: "Програма знайде номер сама", Find: "Знайти акаунт"},
	"META_MEDIA_BASE_URL":  {Label: "Адреса сховища, звідки Meta завантажить відео", Placeholder: "https://media.example.com"},
	"META_MEDIA_DIR":       {Label: "Папка цього сховища на комп’ютері", Placeholder: "D:\\Media", Advanced: true, Pick: "folder"},

	"TELEGRAM_BOT_TOKEN":        {Label: "Ключ бота", Secret: true, Placeholder: "123456:ABC..."},
	"TELEGRAM_CHAT_ID":          {Label: "Номер чату", Placeholder: "123456789"},
	"TELEGRAM_QUIET_MODE":       {Label: "Сповіщення", Choices: choices("false", "Усі одразу", "true", "Лише важливі, решта у звіті")},
	"TELEGRAM_MUTED_EVENTS":     {Label: "Вимкнені події"},
	"TELEGRAM_DIGEST_ENABLED":   {Label: "Щоденний звіт", Choices: choices("true", "Надсилати", "false", "Не надсилати")},
	"TELEGRAM_DIGEST_HOUR":      {Label: "Година щоденного звіту", Placeholder: "21"},
	"TELEGRAM_DIGEST_TZ":        {Label: "Часовий пояс звіту", Placeholder: "Europe/Kyiv"},
	"TELEGRAM_ALLOWED_USER_IDS": {Label: "Хто може надсилати команди", Placeholder: "123456789:view", Advanced: true},

	"BACKUP_EVERY_HOURS":      {Label: "Як часто робити копію", Choices: choices("24", "Щодня", "6", "Кожні 6 годин", "12", "Кожні 12 годин", "72", "Раз на 3 дні", "168", "Раз на тиждень")},
	"BACKUP_KEEP_COUNT":       {Label: "Скільки копій зберігати", Placeholder: "14"},
	"BACKUP_COPY_DIR":         {Label: "Папка для копій", Placeholder: "E:\\Копії ферми", Pick: "folder"},
	"RESTIC_PATH":             {Label: "Файл restic.exe", Placeholder: "Порожньо: знайти автоматично", Advanced: true, Find: findOnPC, Pick: "exe"},
	"BACKUP_SYNC_CMD":         {Label: "Команда зовнішньої копії", Secret: true, Placeholder: "rclone copy ..."},
	"RESTIC_REPOSITORY":       {Label: "Сховище restic", Secret: true, Placeholder: "D:\\backups\\farm або s3:..."},
	"RESTIC_PASSWORD_FILE":    {Label: "Файл пароля restic", Placeholder: "C:\\secrets\\restic.pass", Pick: "file"},
	"HEALTHCHECKS_CYCLE_URL":  {Label: "Адреса перевірки «ферма працює»", Secret: true, Placeholder: "https://hc-ping.com/..."},
	"HEALTHCHECKS_BACKUP_URL": {Label: "Адреса перевірки «копію зроблено»", Secret: true, Placeholder: "https://hc-ping.com/..."},

	"RESEARCH_PRIMARY": {Label: "Першоджерела (сайти через кому)", Placeholder: "city.example.org, gov.example"},
	"RESEARCH_NEWS":    {Label: "Новинні сайти", Placeholder: "news.example.com"},
	"RESEARCH_DOMAINS": {Label: "Довідкові сайти", Placeholder: "museum.example.org"},
	"RESEARCH_CONTACT": {Label: "Ваша пошта для пошуку у Вікіпедії та Wikimedia Commons", Secret: true, Placeholder: "name@example.com"},

	"WHISPER_BACKEND":       {Label: "Рушій розпізнавання", Choices: choices(config.WhisperBackendFasterWhisper, "Звичайний", config.WhisperBackendVulkan, "На відеокарті (Vulkan)")},
	"WHISPER_CPP_PATH":      {Label: "Файл whisper-cli.exe", Placeholder: "Порожньо: знайти автоматично", Find: findOnPC, Pick: "exe"},
	"WHISPER_CPP_MODEL":     {Label: "Файл моделі", Placeholder: "tools\\models\\whisper\\ggml-small.bin", Advanced: true},
	"ADB_PATH":              {Label: "Файл adb.exe", Placeholder: "Порожньо: знайти автоматично", Find: findOnPC, Pick: "exe"},
	"SCRCPY_PATH":           {Label: "Файл scrcpy.exe", Placeholder: "Порожньо: знайти автоматично", Find: findOnPC, Pick: "exe"},
	"SINGBOX_PATH":          {Label: "Файл sing-box.exe", Placeholder: "Порожньо: знайти автоматично", Find: findOnPC, Pick: "exe"},
	"HARDWARE_DEVICE":       {Label: "Пристрій прискорення", Choices: choices("auto", "Автоматично", "cpu", "Процесор", "cuda", "NVIDIA")},
	"DISK_MIN_FREE_GB":      {Label: "Скільки гігабайтів тримати вільними", Placeholder: "15"},
	"OUTBOX_RETENTION_DAYS": {Label: "Скільки днів зберігати опубліковані відео в папці відправлення", Placeholder: "7"},
	"TTS_PROVIDER":          {Label: "Озвучка", Choices: choices("auto", "Автоматично", "edge", "Edge через інтернет", "local", "Лише на цьому ПК")},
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
	Find        string        `json:"find,omitempty"`
	Pick        string        `json:"pick,omitempty"`
	Fixed       bool          `json:"fixed,omitempty"` // a variable of Windows decides, the form cannot change it
}

func (s *Server) integrationRoutes() {
	s.mux.HandleFunc("GET /api/integrations", s.handleIntegrationsGet)
	s.mux.HandleFunc("POST /api/integrations", s.handleIntegrationsSave)
	s.mux.HandleFunc("POST /api/integrations/check", s.handleIntegrationsCheck)
	s.mux.HandleFunc("POST /api/integrations/disconnect", s.handleIntegrationsDisconnect)
	s.mux.HandleFunc("POST /api/integrations/options", s.handleIntegrationsOptions)
	s.mux.HandleFunc("POST /api/integrations/pick", s.handleIntegrationsPick)
	s.mux.HandleFunc("GET /api/integrations/channel", s.handleSocial)
	s.mux.HandleFunc("POST /api/integrations/channel", s.handleSocialConfirm)
	s.mux.HandleFunc("POST /api/integrations/renew", s.handleSocialRenew)
	s.mux.HandleFunc("POST /api/integrations/search", s.handleIntegrationsSearch)
	s.mux.HandleFunc("GET /api/llm/spending", s.handleSpending)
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
			Choices: meta.Choices, Advanced: meta.Advanced, Find: meta.Find, Pick: meta.Pick, Fixed: config.FixedByProcess(key)}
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
