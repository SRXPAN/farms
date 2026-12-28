package config

import (
	"os"
	"strconv"
	"strings"
)

// LookupSecret resolves a dynamic secret reference (such as proxies.secret_ref)
// checking process environment first, then extra .env keys.
func (c Config) LookupSecret(ref string) (string, bool) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", false
	}
	if envVal, ok := os.LookupEnv(ref); ok {
		trimmed := strings.TrimSpace(envVal)
		return trimmed, trimmed != ""
	}
	if val, ok := c.Extras[ref]; ok {
		trimmed := strings.TrimSpace(val)
		return trimmed, trimmed != ""
	}
	return "", false
}

// SecretValues returns deduplicated secret strings (>= 4 chars) for log redaction,
// optionally resolving any additional env ref names (such as proxies.secret_ref).
func (c Config) SecretValues(extraRefs ...string) []string {
	seen := make(map[string]struct{})
	var out []string
	add := func(v string) {
		v = strings.TrimSpace(v)
		if len(v) < 4 {
			return
		}
		if _, ok := seen[v]; ok {
			return
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}

	add(c.LLMAPIKey)
	add(c.TelegramBotToken)
	for k, v := range c.Extras {
		if IsSecret(k) {
			add(v)
		}
	}
	for _, ref := range extraRefs {
		if v, ok := c.LookupSecret(ref); ok {
			add(v)
		}
	}
	for _, kv := range os.Environ() {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if IsSecret(k) {
			add(v)
		}
	}
	return out
}

// IsSecret reports whether the value of a parameter may never be shown, logged or stored in the open.
func IsSecret(k string) bool {
	return strings.HasPrefix(k, "PROXY_") ||
		strings.HasPrefix(k, "HEALTHCHECKS_") ||
		k == "RESTIC_REPOSITORY" || k == "BACKUP_SYNC_CMD" || // an address or a command may carry the access itself
		k == "RESEARCH_CONTACT" || // a personal address, sent only to the search API
		strings.HasSuffix(k, "_SECRET") ||
		strings.HasSuffix(k, "_TOKEN") ||
		strings.HasSuffix(k, "_PASSWORD") ||
		strings.HasSuffix(k, "_API_KEY")
}

// Redacted returns a map of config keys safe for logging with secrets masked.
func (c Config) Redacted() map[string]string {
	m := map[string]string{
		"HARDWARE_DEVICE":           c.HardwareDevice,
		"LLM_PROVIDER":              c.LLMProvider,
		"LLM_BASE_URL":              c.LLMBaseURL,
		"LLM_API_KEY":               maskSecret(c.LLMAPIKey),
		"LLM_MODEL":                 c.LLMModel,
		"TELEGRAM_BOT_TOKEN":        redactedToken(c.TelegramBotToken),
		"TELEGRAM_CHAT_ID":          c.TelegramChatID,
		"OUTBOX_RETENTION_DAYS":     strconv.Itoa(c.OutboxRetentionDays),
		"BACKUP_KEEP_COUNT":         strconv.Itoa(c.BackupKeepCount),
		"DISK_MIN_FREE_GB":          strconv.Itoa(c.DiskMinFreeGB),
		"JITTER_MIN_MINUTES":        strconv.Itoa(c.JitterMinMinutes),
		"JITTER_MAX_MINUTES":        strconv.Itoa(c.JitterMaxMinutes),
		"HTTP_ADDR":                 c.HTTPAddr,
		"INGEST_MAX_HEIGHT":         strconv.Itoa(c.IngestMaxHeight),
		"INGEST_MAX_SOURCE_MINUTES": strconv.Itoa(c.IngestMaxSourceMinutes),
		"TTS_PROVIDER":              c.TTSProvider,
		"ALLOCATOR_MODE":            c.AllocatorMode,
		"FFMPEG_ENCODER":            c.FFMPEGEncoder,
	}
	c.redactedLLM(m)
	for k, v := range c.Extras {
		if strings.HasPrefix(k, "TRACKER_") && IsSecret(k) {
			m[k] = "***"
		} else if strings.HasPrefix(k, "PROXY_") || k == "META_ACCESS_TOKEN" || k == "THREADS_ACCESS_TOKEN" {
			m[k] = redactedToken(v)
		} else {
			m[k] = maskSecret(v)
		}
	}
	c.redactedAndroid(m)
	return m
}

func redactedToken(token string) string {
	if token == "" {
		return ""
	}
	return "****"
}

func maskSecret(s string) string {
	if s == "" {
		return ""
	}
	if len(s) <= 4 {
		return "****"
	}
	return "****" + s[len(s)-4:]
}
