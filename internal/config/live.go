package config

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
)

var (
	// ErrDisconnected stops a running client whose key was removed.
	ErrDisconnected = errors.New("сервіс від’єднано, запит не надіслано")
	// ErrChanged stops a running client whose service or account was replaced: the new key belongs to another address.
	ErrChanged = errors.New("підключення змінено під час роботи, запустіть дію ще раз")
)

// Live reads the parameters again. Work that takes minutes asks for them before every request, so a replaced key is used
// at once and a removed one never leaves the computer again. A configuration made in memory stays as it is.
func (c Config) Live() (Config, error) {
	if c.path == "" {
		return c, nil
	}
	return Load(c.path)
}

// FromFile reports whether Live has a file to read again.
func (c Config) FromFile() bool { return c.path != "" }

// LiveSecret returns the present value of a key. The names in same must not have changed since c was loaded.
func (c Config) LiveSecret(key string, same ...string) (string, error) {
	now, err := c.Live()
	if err != nil {
		return "", errors.New("не вдалося прочитати налаштування")
	}
	for _, name := range same {
		if now.Value(name) != c.Value(name) {
			return "", ErrChanged
		}
	}
	value := now.Value(key)
	if value == "" {
		return "", ErrDisconnected
	}
	return value, nil
}

// LiveLLM returns the endpoint with the key that is valid now.
func (c Config) LiveLLM(ep LLMEndpoint) (LLMEndpoint, error) {
	now, err := c.Live()
	if err != nil {
		return ep, errors.New("не вдалося прочитати налаштування моделі")
	}
	if c.path == "" || ep.Role != RolePrimary {
		return ep, nil
	}
	fresh := now.PrimaryLLM()
	if fresh.Provider != ep.Provider || fresh.BaseURL != ep.BaseURL {
		return ep, ErrChanged
	}
	if ep.APIKey != "" && fresh.APIKey == "" {
		return ep, ErrDisconnected
	}
	ep.APIKey = fresh.APIKey
	return ep, nil
}

// Value returns any parameter as text: the typed ones the way they were written, the others through LookupSecret.
func (c Config) Value(key string) string {
	if value, ok := c.typed()[key]; ok {
		return value
	}
	value, _ := c.LookupSecret(key)
	return value
}

func (c Config) typed() map[string]string {
	m := map[string]string{"HARDWARE_DEVICE": c.HardwareDevice, "LLM_PROVIDER": c.LLMProvider, "LLM_BASE_URL": c.LLMBaseURL,
		"LLM_API_KEY": c.LLMAPIKey, "LLM_MODEL": c.LLMModel, "TELEGRAM_BOT_TOKEN": c.TelegramBotToken, "TELEGRAM_CHAT_ID": c.TelegramChatID,
		"HTTP_ADDR": c.HTTPAddr, "TTS_PROVIDER": c.TTSProvider, "ALLOCATOR_MODE": c.AllocatorMode, "FFMPEG_ENCODER": c.FFMPEGEncoder,
		"LLM_ROUTING_MODE": c.LLMRoutingMode, "LOCAL_LLM_BASE_URL": c.LocalLLMBaseURL, "LOCAL_LLM_MODEL": c.LocalLLMModel}
	for key, n := range map[string]int{"OUTBOX_RETENTION_DAYS": c.OutboxRetentionDays, "BACKUP_KEEP_COUNT": c.BackupKeepCount, "DISK_MIN_FREE_GB": c.DiskMinFreeGB,
		"JITTER_MIN_MINUTES": c.JitterMinMinutes, "JITTER_MAX_MINUTES": c.JitterMaxMinutes, "INGEST_MAX_HEIGHT": c.IngestMaxHeight, "INGEST_MAX_SOURCE_MINUTES": c.IngestMaxSourceMinutes} {
		m[key] = strconv.Itoa(n)
	}
	return m
}

// extraKeys are the parameters outside of envKeys. TestSettingsSpec compares both lists with .env.example.
var extraKeys = strings.Fields(`
	LLM_PAID_FALLBACK LLM_PRICED_MODEL LLM_INPUT_USD_PER_MILLION LLM_OUTPUT_USD_PER_MILLION LLM_MONTHLY_CAP_USD LLM_DAILY_TOKEN_LIMIT
	LLM_VIDEO_TOKEN_LIMIT LLM_MAX_OUTPUT_TOKENS LLM_BREAKER_FAILURES PEXELS_API_KEY PIXABAY_API_KEY FAL_API_KEY FAL_API_URL RESEARCH_PRIMARY
	RESEARCH_NEWS RESEARCH_DOMAINS RESEARCH_CONTACT YTDLP_POT_PROVIDER_URL WHISPER_BACKEND WHISPER_CPP_PATH
	WHISPER_CPP_MODEL META_ACCESS_TOKEN IG_USER_ID IG_LOGIN THREADS_ACCESS_TOKEN THREADS_USER_ID META_MEDIA_BASE_URL META_MEDIA_DIR TRACKER_ORIGIN TRACKER_PULL_TOKEN
	TRACKER_SIGNING_SECRET TRACKER_APPEND_CAPTION TRACKER_API_URL TRACKER_API_TOKEN AUTOPILOT_ENABLED AUTOPILOT_PERSIST
	AUTOPILOT_TICK_SEC SHADOWBAN_MIN_VIEWS ALLOW_EXPERIMENTAL_ADB ADB_PATH SCRCPY_PATH ANDROID_MIN_BATTERY_PCT
	ANDROID_MAX_TEMP_C SINGBOX_PATH SINGBOX_BIND_HOST SINGBOX_PORT_BASE TELEGRAM_ALLOWED_USER_IDS TELEGRAM_QUIET_MODE
	TELEGRAM_DIGEST_HOUR TELEGRAM_DIGEST_ENABLED TELEGRAM_DIGEST_TZ TELEGRAM_MUTED_EVENTS TELEGRAM_API_URL HEALTHCHECKS_CYCLE_URL HEALTHCHECKS_BACKUP_URL
	BACKUP_EVERY_HOURS BACKUP_COPY_DIR BACKUP_SYNC_CMD RESTIC_REPOSITORY RESTIC_PASSWORD_FILE RESTIC_PATH`)

// KnownKeys lists every parameter of .env except the proxies, whose names the owner chooses.
func KnownKeys() []string { return slices.Concat(envKeys, extraKeys) }

// Unknown finds names in .env that nothing reads, each with the parameter it resembles ("" when there is none).
func (c Config) Unknown() map[string]string {
	known := KnownKeys()
	out := map[string]string{}
	for name := range c.Extras {
		if slices.Contains(known, name) || proxyRef.MatchString(name) {
			continue
		}
		best, distance := "", 4
		for _, key := range known {
			if d := edits(name, key); d < distance {
				best, distance = key, d
			}
		}
		out[name] = best
	}
	return out
}

func edits(a, b string) int {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := range len(a) {
		last := row[0]
		row[0] = i + 1
		for j := range len(b) {
			cost := last
			if a[i] != b[j] {
				cost++
			}
			last = row[j+1]
			row[j+1] = min(cost, row[j+1]+1, row[j]+1)
		}
	}
	return row[len(b)]
}

// WhileConnected returns a context for work that already holds the keys, such as a running adapter. Removing one of
// them ends the work, because it cannot be told to forget the key. A replaced key does not: the old work finishes.
func (c Config) WhileConnected(ctx context.Context, keys ...string) (context.Context, func()) {
	ctx, cancel := context.WithCancelCause(ctx)
	held := slices.DeleteFunc(slices.Clone(keys), func(key string) bool { return c.Value(key) == "" })
	if c.path != "" && len(held) > 0 {
		go func() {
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				}
				now, err := c.Live()
				if err == nil && slices.ContainsFunc(held, func(key string) bool { return now.Value(key) == "" }) {
					cancel(ErrDisconnected)
					return
				}
			}
		}()
	}
	return ctx, func() { cancel(nil) }
}
