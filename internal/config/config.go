// Package config loads, validates, and redacts runtime configuration from .env
// files and process environment variables.
package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
)

// ErrEnvMissing indicates that the target .env file does not exist.
var ErrEnvMissing = errors.New("файл .env не знайдено")

var envKeys = []string{
	"HARDWARE_DEVICE",
	"LLM_PROVIDER",
	"LLM_BASE_URL",
	"LLM_API_KEY",
	"LLM_MODEL",
	"TELEGRAM_BOT_TOKEN",
	"TELEGRAM_CHAT_ID",
	"OUTBOX_RETENTION_DAYS",
	"BACKUP_KEEP_COUNT",
	"DISK_MIN_FREE_GB",
	"JITTER_MIN_MINUTES",
	"JITTER_MAX_MINUTES",
	"HTTP_ADDR",
	"INGEST_MAX_HEIGHT",
	"INGEST_MAX_SOURCE_MINUTES",
	"TTS_PROVIDER",
	"ALLOCATOR_MODE",
	"FFMPEG_ENCODER",
	"LLM_ROUTING_MODE",
	"LOCAL_LLM_BASE_URL",
	"LOCAL_LLM_MODEL",
}

var validFFMPEGEncoders = []string{
	"auto", "h264_nvenc", "h264_amf", "h264_qsv", "h264_videotoolbox", "libx264",
}

// Config holds validated runtime configuration loaded from .env and process env.
type Config struct {
	HardwareDevice         string
	LLMProvider            string
	LLMBaseURL             string
	LLMAPIKey              string
	LLMModel               string
	LLMRoutingMode         string // single | hybrid
	LocalLLMBaseURL        string // LM Studio endpoint for routine tasks (hybrid)
	LocalLLMModel          string
	TelegramBotToken       string
	TelegramChatID         string
	OutboxRetentionDays    int
	BackupKeepCount        int
	DiskMinFreeGB          int
	JitterMinMinutes       int
	JitterMaxMinutes       int
	HTTPAddr               string
	IngestMaxHeight        int
	IngestMaxSourceMinutes int
	TTSProvider            string
	AllocatorMode          string
	FFMPEGEncoder          string
	Extras                 map[string]string

	parseErrs []error
	path      string            // the file it was loaded from, see Live
	sources   map[string]string // where every value came from, see Source
	vaultErr  error             // the protected keys cannot be opened by this account
}

// Load reads the parameters of envPath together with the protected keys beside it. Variables of the process win.
func Load(envPath string) (Config, error) {
	values, sources, vaultErr, err := readValues(envPath)
	if err != nil {
		return Config{}, err
	}
	return build(envPath, values, sources, vaultErr), nil
}

func build(envPath string, values, sources map[string]string, vaultErr error) Config {
	for _, key := range envKeys {
		if envVal, ok := os.LookupEnv(key); ok {
			values[key] = envVal
		}
	}

	extras := make(map[string]string)
	for k, v := range values {
		if slices.Contains(envKeys, k) {
			continue
		}
		if envVal, ok := os.LookupEnv(k); ok {
			v = envVal
		}
		extras[k] = strings.TrimSpace(v)
	}

	cfg := Config{
		HardwareDevice:   strings.TrimSpace(values["HARDWARE_DEVICE"]),
		LLMProvider:      strings.TrimSpace(values["LLM_PROVIDER"]),
		LLMBaseURL:       strings.TrimSpace(values["LLM_BASE_URL"]),
		LLMAPIKey:        strings.TrimSpace(values["LLM_API_KEY"]),
		LLMModel:         strings.TrimSpace(values["LLM_MODEL"]),
		TelegramBotToken: strings.TrimSpace(values["TELEGRAM_BOT_TOKEN"]),
		TelegramChatID:   strings.TrimSpace(values["TELEGRAM_CHAT_ID"]),
		HTTPAddr:         strings.TrimSpace(values["HTTP_ADDR"]),
		TTSProvider:      strings.TrimSpace(values["TTS_PROVIDER"]),
		AllocatorMode:    strings.TrimSpace(values["ALLOCATOR_MODE"]),
		FFMPEGEncoder:    strings.TrimSpace(values["FFMPEG_ENCODER"]),
		Extras:           extras,
		path:             envPath,
		sources:          sources,
		vaultErr:         vaultErr,
	}
	if cfg.AllocatorMode == "" {
		cfg.AllocatorMode = "auto"
	}
	if cfg.TTSProvider == "" {
		cfg.TTSProvider = "auto"
	}
	if cfg.FFMPEGEncoder == "" {
		cfg.FFMPEGEncoder = "auto"
	}
	cfg.loadLLMRouting(values)
	if cfg.LLMBaseURL == "" {
		cfg.LLMBaseURL = DefaultLLMBaseURL(cfg.LLMProvider)
	}

	cfg.OutboxRetentionDays = parseOptionalIntField("OUTBOX_RETENTION_DAYS", values["OUTBOX_RETENTION_DAYS"], 7, &cfg.parseErrs)
	cfg.BackupKeepCount = parseOptionalIntField("BACKUP_KEEP_COUNT", values["BACKUP_KEEP_COUNT"], 14, &cfg.parseErrs)
	cfg.DiskMinFreeGB = parseOptionalIntField("DISK_MIN_FREE_GB", values["DISK_MIN_FREE_GB"], 15, &cfg.parseErrs)
	cfg.JitterMinMinutes = parseIntField("JITTER_MIN_MINUTES", values["JITTER_MIN_MINUTES"], &cfg.parseErrs)
	cfg.JitterMaxMinutes = parseIntField("JITTER_MAX_MINUTES", values["JITTER_MAX_MINUTES"], &cfg.parseErrs)
	cfg.IngestMaxHeight = parseOptionalIntField("INGEST_MAX_HEIGHT", values["INGEST_MAX_HEIGHT"], 1080, &cfg.parseErrs)
	cfg.IngestMaxSourceMinutes = parseOptionalIntField("INGEST_MAX_SOURCE_MINUTES", values["INGEST_MAX_SOURCE_MINUTES"], 45, &cfg.parseErrs)

	return cfg
}

func parseOptionalIntField(name, raw string, def int, errs *[]error) int {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return def
	}
	n, err := strconv.Atoi(trimmed)
	if err != nil {
		*errs = append(*errs, fmt.Errorf("%s: некоректне ціле число %q", name, trimmed))
		return -1
	}
	if n == 0 {
		return -1
	}
	return n
}

func parseIntField(name, raw string, errs *[]error) int {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		*errs = append(*errs, fmt.Errorf("%s: значення обов'язкове та має бути цілим числом", name))
		return 0
	}
	n, err := strconv.Atoi(trimmed)
	if err != nil {
		*errs = append(*errs, fmt.Errorf("%s: некоректне ціле число %q", name, trimmed))
		return 0
	}
	return n
}

// Validate checks all configuration fields and returns all validation errors found.
func (c Config) Validate() []error { return c.validate(true) }

// ValidateLocal leaves out the text model: a video of an author's ready text never calls it.
func (c Config) ValidateLocal() []error { return c.validate(false) }

func (c Config) validate(model bool) []error {
	var errs []error
	errs = append(errs, c.parseErrs...)
	if c.vaultErr != nil {
		errs = append(errs, fmt.Errorf("захищені ключі: %w", c.vaultErr))
	}

	switch c.HardwareDevice {
	case "auto", "cuda", "mps", "cpu":
	default:
		errs = append(errs, fmt.Errorf("HARDWARE_DEVICE має бути одним із [auto, cuda, mps, cpu], отримано %q", c.HardwareDevice))
	}

	if model {
		errs = append(errs, c.validateLLM()...)
	}
	if _, err := c.Android(); err != nil {
		errs = append(errs, err)
	}
	if _, err := c.SingBox(); err != nil {
		errs = append(errs, err)
	}
	if _, err := c.PotProviderURL(); err != nil {
		errs = append(errs, err)
	}
	if _, err := c.Whisper(); err != nil {
		errs = append(errs, err)
	}

	if c.OutboxRetentionDays > 36500 {
		errs = append(errs, errors.New("OUTBOX_RETENTION_DAYS має бути <= 36500"))
	}
	if c.OutboxRetentionDays < 0 || c.BackupKeepCount < 0 {
		errs = append(errs, errors.New("OUTBOX_RETENTION_DAYS та BACKUP_KEEP_COUNT мають бути > 0"))
	}
	if c.DiskMinFreeGB <= 0 {
		errs = append(errs, fmt.Errorf("DISK_MIN_FREE_GB має бути > 0, отримано %d", c.DiskMinFreeGB))
	}

	if c.JitterMinMinutes > 0 || c.JitterMaxMinutes < 0 || c.JitterMinMinutes >= c.JitterMaxMinutes {
		errs = append(errs, fmt.Errorf(
			"JITTER_MIN_MINUTES (%d) та JITTER_MAX_MINUTES (%d) мають задовольняти умову MIN <= 0 <= MAX і MIN < MAX",
			c.JitterMinMinutes, c.JitterMaxMinutes,
		))
	}

	host, port, err := net.SplitHostPort(c.HTTPAddr)
	if err != nil || host == "" || port == "" {
		errs = append(errs, fmt.Errorf("HTTP_ADDR має бути у форматі host:port, отримано %q", c.HTTPAddr))
	} else if p, pErr := strconv.Atoi(port); pErr != nil || p < 1 || p > 65535 {
		errs = append(errs, fmt.Errorf("HTTP_ADDR має некоректний порт %q", port))
	}

	if c.IngestMaxHeight != 0 && (c.IngestMaxHeight < 144 || c.IngestMaxHeight > 2160) {
		errs = append(errs, fmt.Errorf("INGEST_MAX_HEIGHT має бути в межах [144..2160], отримано %d", c.IngestMaxHeight))
	}
	if c.IngestMaxSourceMinutes != 0 && (c.IngestMaxSourceMinutes < 1 || c.IngestMaxSourceMinutes > 240) {
		errs = append(errs, fmt.Errorf("INGEST_MAX_SOURCE_MINUTES має бути в межах [1..240], отримано %d", c.IngestMaxSourceMinutes))
	}
	if c.AllocatorMode != "" && c.AllocatorMode != "auto" && c.AllocatorMode != "manual" {
		errs = append(errs, errors.New("ALLOCATOR_MODE має бути auto або manual"))
	}
	if c.TTSProvider != "" && !slices.Contains([]string{"auto", "edge", "local"}, c.TTSProvider) {
		errs = append(errs, fmt.Errorf("TTS_PROVIDER має бути auto, edge або local, отримано %q", c.TTSProvider))
	}
	if c.FFMPEGEncoder != "" && !slices.Contains(validFFMPEGEncoders, c.FFMPEGEncoder) {
		errs = append(errs, fmt.Errorf("FFMPEG_ENCODER має бути одним із %v, отримано %q", validFFMPEGEncoders, c.FFMPEGEncoder))
	}

	return errs
}

func validateHTTPURL(raw string) error {
	if raw == "" {
		return errors.New("значення не може бути порожнім")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("некоректний URL %q: %w", raw, err)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("очікується http:// або https:// URL з хостом, отримано %q", raw)
	}
	return nil
}
