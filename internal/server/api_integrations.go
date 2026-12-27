package server

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"farms/internal/config"
	"farms/internal/doctor"
)

type integrationFieldMeta struct {
	Label       string
	Secret      bool
	Placeholder string
}

var integrationFieldSpecs = map[string]integrationFieldMeta{
	"LLM_API_KEY":             {Label: "Ключ моделі, яка пише текст", Secret: true, Placeholder: "AIza..."},
	"PEXELS_API_KEY":          {Label: "Ключ API Pexels", Secret: true, Placeholder: "pxl_..."},
	"PIXABAY_API_KEY":         {Label: "Ключ API Pixabay", Secret: true, Placeholder: "12345678-..."},
	"YTDLP_POT_PROVIDER_URL":  {Label: "URL PO-token провайдера", Secret: false, Placeholder: "http://127.0.0.1:4416"},
	"TRACKER_ORIGIN":          {Label: "URL трекера кліків", Secret: false, Placeholder: "https://go.example.com"},
	"TRACKER_PULL_TOKEN":      {Label: "Токен трекера", Secret: true, Placeholder: "Bearer / pull token"},
	"META_ACCESS_TOKEN":       {Label: "Meta Access Token", Secret: true, Placeholder: "EAAG..."},
	"IG_USER_ID":              {Label: "Instagram User ID", Secret: false, Placeholder: "1784140..."},
	"THREADS_USER_ID":         {Label: "Threads User ID", Secret: false, Placeholder: "261..."},
	"TELEGRAM_BOT_TOKEN":      {Label: "Telegram Bot Token", Secret: true, Placeholder: "123456:ABC-..."},
	"TELEGRAM_CHAT_ID":        {Label: "Telegram Chat ID", Secret: false, Placeholder: "-100..."},
	"BACKUP_SYNC_CMD":         {Label: "Команда зовнішнього бекапу", Secret: false, Placeholder: "rclone copy ..."},
	"RESTIC_REPOSITORY":       {Label: "Репозиторій restic", Secret: false, Placeholder: "D:\\backups\\farms-restic або s3:..."},
	"RESTIC_PASSWORD_FILE":    {Label: "Файл пароля restic", Secret: false, Placeholder: "C:\\secrets\\restic.pass"},
	"HEALTHCHECKS_CYCLE_URL":  {Label: "Ping URL циклу планувальника", Secret: true, Placeholder: "https://hc-ping.com/..."},
	"HEALTHCHECKS_BACKUP_URL": {Label: "Ping URL успішного бекапу", Secret: true, Placeholder: "https://hc-ping.com/..."},
	"RESEARCH_PRIMARY":        {Label: "Першоджерела (сайти через кому)", Secret: false, Placeholder: "city.example.org, gov.example"},
	"RESEARCH_NEWS":           {Label: "Новинні сайти", Secret: false, Placeholder: "news.example.com"},
	"RESEARCH_DOMAINS":        {Label: "Довідкові сайти", Secret: false, Placeholder: "museum.example.org"},
	"RESEARCH_CONTACT":        {Label: "Пошта для пошуку MediaWiki", Secret: true, Placeholder: "name@example.com"},
	"WHISPER_BACKEND":         {Label: "Рушій транскрипції", Secret: false, Placeholder: "faster_whisper / whisper_cpp_vulkan"},
	"WHISPER_CPP_PATH":        {Label: "Шлях до whisper-cli.exe", Secret: false, Placeholder: "tools\\whisper-cpp\\whisper-cli.exe"},
	"WHISPER_CPP_MODEL":       {Label: "Шлях до GGML моделі", Secret: false, Placeholder: "tools\\models\\whisper\\ggml-small.bin"},
	"ADB_PATH":                {Label: "Шлях до adb.exe", Secret: false, Placeholder: "adb або C:\\platform-tools\\adb.exe"},
	"SCRCPY_PATH":             {Label: "Шлях до scrcpy.exe", Secret: false, Placeholder: "scrcpy або шлях до .exe"},
	"SINGBOX_PATH":            {Label: "Шлях до sing-box.exe", Secret: false, Placeholder: "tools\\sing-box\\sing-box.exe"},
	"HARDWARE_DEVICE":         {Label: "Пристрій прискорення", Secret: false, Placeholder: "auto / cpu / cuda"},
	"DISK_MIN_FREE_GB":        {Label: "Поріг вільного місця (ГБ)", Secret: false, Placeholder: "15"},
	"TTS_PROVIDER":            {Label: "Провайдер озвучки", Secret: false, Placeholder: "auto / edge / local"},
}

type integrationKeyState struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Set         bool   `json:"set"`
	Secret      bool   `json:"secret"`
	Masked      string `json:"masked"`
	Placeholder string `json:"placeholder"`
}

func (s *Server) integrationRoutes() {
	s.mux.HandleFunc("GET /api/integrations", s.handleIntegrationsGet)
	s.mux.HandleFunc("POST /api/integrations", s.handleIntegrationsSave)
}

func maskIntegrationValue(val string, secret bool) string {
	val = strings.TrimSpace(val)
	if val == "" {
		return ""
	}
	if !secret {
		return val
	}
	runes := []rune(val)
	if len(runes) <= 6 {
		return strings.Repeat("*", len(runes))
	}
	return string(runes[:3]) + strings.Repeat("*", min(8, len(runes)-5)) + string(runes[len(runes)-2:])
}

func allowedKeysForCheck(check string) ([]string, bool) {
	if check != "" {
		keys, ok := integrationKeys[check]
		if !ok {
			return nil, false
		}
		return keys, true
	}
	seen := map[string]bool{}
	var all []string
	for _, list := range integrationKeys {
		for _, k := range list {
			if !seen[k] {
				seen[k] = true
				all = append(all, k)
			}
		}
	}
	return all, true
}

func lookupConfigKey(cfg config.Config, key string) (string, bool) {
	switch key {
	case "LLM_API_KEY":
		v := strings.TrimSpace(cfg.LLMAPIKey)
		return v, v != ""
	case "TELEGRAM_BOT_TOKEN":
		v := strings.TrimSpace(cfg.TelegramBotToken)
		return v, v != ""
	case "TELEGRAM_CHAT_ID":
		v := strings.TrimSpace(cfg.TelegramChatID)
		return v, v != ""
	case "HARDWARE_DEVICE":
		v := strings.TrimSpace(cfg.HardwareDevice)
		return v, v != ""
	case "DISK_MIN_FREE_GB":
		if cfg.DiskMinFreeGB > 0 {
			return strconv.Itoa(cfg.DiskMinFreeGB), true
		}
		return "", false
	case "TTS_PROVIDER":
		v := strings.TrimSpace(cfg.TTSProvider)
		return v, v != ""
	default:
		return cfg.LookupSecret(key)
	}
}

func buildIntegrationStates(cfg config.Config, keys []string) []integrationKeyState {
	out := make([]integrationKeyState, 0, len(keys))
	for _, key := range keys {
		meta, ok := integrationFieldSpecs[key]
		if !ok {
			continue
		}
		val, isSet := lookupConfigKey(cfg, key)
		out = append(out, integrationKeyState{
			Key:         key,
			Label:       meta.Label,
			Set:         isSet,
			Secret:      meta.Secret,
			Masked:      maskIntegrationValue(val, meta.Secret),
			Placeholder: meta.Placeholder,
		})
	}
	return out
}

func (s *Server) handleIntegrationsGet(w http.ResponseWriter, r *http.Request) {
	checkName := strings.TrimSpace(r.URL.Query().Get("check"))
	keys, ok := allowedKeysForCheck(checkName)
	if !ok {
		writeErr(w, http.StatusBadRequest, errors.New("невідомий модуль інтеграції"))
		return
	}
	cfg, err := s.loadConfig()
	if err != nil {
		cfg = config.Config{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"check":  checkName,
		"fields": buildIntegrationStates(cfg, keys),
		"modules": func() map[string][]integrationKeyState {
			if checkName != "" {
				return nil
			}
			m := make(map[string][]integrationKeyState, len(integrationKeys))
			for mod, modKeys := range integrationKeys {
				m[mod] = buildIntegrationStates(cfg, modKeys)
			}
			return m
		}(),
	})
}

func (s *Server) handleIntegrationsSave(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Check   string            `json:"check"`
		Values  map[string]string `json:"values"`
		Recheck bool              `json:"recheck"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if len(body.Values) == 0 {
		writeErr(w, http.StatusBadRequest, errors.New("немає параметрів для збереження"))
		return
	}
	checkName := strings.TrimSpace(body.Check)
	if checkName != "" {
		if _, ok := integrationKeys[checkName]; !ok {
			writeErr(w, http.StatusBadRequest, errors.New("невідомий модуль інтеграції"))
			return
		}
	}
	if strings.TrimSpace(s.opts.EnvPath) == "" {
		writeErr(w, http.StatusConflict, errors.New("шлях до .env не налаштовано"))
		return
	}
	updates := map[string]string{}
	allowed := map[string]bool{}
	if checkName != "" {
		for _, k := range integrationKeys[checkName] {
			allowed[k] = true
		}
	}
	var updatedKeys []string
	for k, v := range body.Values {
		key := strings.TrimSpace(k)
		if _, known := integrationFieldSpecs[key]; !known || (checkName != "" && !allowed[key]) {
			writeErr(w, http.StatusBadRequest, errors.New("недозволений параметр .env: "+key))
			return
		}
		val := strings.TrimSpace(v)
		if strings.ContainsAny(val, "\r\n\x00\"'") || len(val) > 512 {
			writeErr(w, http.StatusBadRequest, errors.New("некоректне значення для "+key))
			return
		}
		updates[key] = val
		updatedKeys = append(updatedKeys, key)
	}
	if err := upsertEnvSecretsWithBackup(s.opts.EnvPath, updates); err != nil {
		writeErr(w, http.StatusInternalServerError, errors.New("не вдалося оновити .env"))
		return
	}
	cfg, _ := s.loadConfig()
	resp := map[string]any{
		"ok":     true,
		"check":  checkName,
		"fields": buildIntegrationStates(cfg, updatedKeys),
	}
	if body.Recheck && checkName != "" {
		ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
		defer cancel()
		if chk, err := doctor.Recheck(ctx, doctor.DefaultDepsForRoot(s.opts.Root), s.opts.Root, cfg, checkName); err == nil {
			resp["result"] = chk
		} else {
			resp["recheck_error"] = err.Error()
		}
	}
	s.feed.add("info", "Оновлено параметри інтеграції"+func() string {
		if checkName != "" {
			return " (" + checkName + ")"
		}
		return ""
	}())
	writeJSON(w, http.StatusOK, resp)
}

func upsertEnvSecretsWithBackup(envPath string, updates map[string]string) error {
	raw, err := os.ReadFile(envPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err == nil && len(raw) > 0 {
		bak := envPath + ".bak"
		if _, statErr := os.Stat(bak); errors.Is(statErr, os.ErrNotExist) {
			_ = os.WriteFile(bak, raw, 0o600)
		}
	}
	sep := "\n"
	if strings.Contains(string(raw), "\r\n") {
		sep = "\r\n"
	}
	lines := []string{}
	if len(raw) > 0 {
		lines = strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
		if len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
	}
	done := map[string]bool{}
	for i, line := range lines {
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		eq := strings.IndexByte(trim, '=')
		if eq <= 0 {
			continue
		}
		k := strings.TrimSpace(trim[:eq])
		if val, ok := updates[k]; ok {
			lines[i] = k + "=" + val
			done[k] = true
		}
	}
	for k, val := range updates {
		if !done[k] {
			lines = append(lines, k+"="+val)
		}
	}
	out := strings.Join(lines, sep) + sep
	if err := os.MkdirAll(filepath.Dir(envPath), 0o755); err != nil {
		return err
	}
	tmp := envPath + ".tmp"
	if err := os.WriteFile(tmp, []byte(out), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, envPath)
}
