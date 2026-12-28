package server

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"strings"
	"time"

	"farms/internal/backup"
	"farms/internal/doctor"
	"farms/internal/regions"
)

// integrationKeys lists the fields of every form. Adding one here is not enough: docs/specs/settings.md has to describe it.
var integrationKeys = map[string][]string{
	"llm":              {"LLM_PROVIDER", "LLM_API_KEY", "LLM_MODEL", "LLM_BASE_URL"},
	"llm:local":        {"LLM_ROUTING_MODE", "LOCAL_LLM_MODEL", "LLM_PAID_FALLBACK", "LOCAL_LLM_BASE_URL"},
	"llm:limits":       {"LLM_INPUT_USD_PER_MILLION", "LLM_OUTPUT_USD_PER_MILLION", "LLM_MONTHLY_CAP_USD", "LLM_DAILY_TOKEN_LIMIT", "LLM_VIDEO_TOKEN_LIMIT"},
	"voice":            {"TTS_PROVIDER"},
	"stocks:pexels":    {"PEXELS_API_KEY"},
	"stocks:pixabay":   {"PIXABAY_API_KEY"},
	"art:fal":          {falKey},
	alwaysOn:           {},
	"bgutil:pot":       {"YTDLP_POT_PROVIDER_URL"},
	"tracker":          {"TRACKER_ORIGIN", "TRACKER_PULL_TOKEN", "TRACKER_SIGNING_SECRET", "TRACKER_APPEND_CAPTION"},
	"meta:instagram":   {"META_ACCESS_TOKEN", "IG_USER_ID", "META_MEDIA_BASE_URL", "META_MEDIA_DIR", "IG_LOGIN"},
	"meta:threads":     {"THREADS_ACCESS_TOKEN", "THREADS_USER_ID", "META_MEDIA_BASE_URL", "META_MEDIA_DIR"},
	"telegram":         {"TELEGRAM_BOT_TOKEN", "TELEGRAM_CHAT_ID", "TELEGRAM_QUIET_MODE", "TELEGRAM_MUTED_EVENTS", "TELEGRAM_DIGEST_ENABLED", "TELEGRAM_DIGEST_HOUR", "TELEGRAM_DIGEST_TZ", "TELEGRAM_ALLOWED_USER_IDS"},
	"backup:plan":      {"BACKUP_EVERY_HOURS", "BACKUP_KEEP_COUNT"},
	backup.ToFolder:    {"BACKUP_COPY_DIR"},
	backup.ToRestic:    {"RESTIC_REPOSITORY", "RESTIC_PASSWORD_FILE", "RESTIC_PATH"},
	backup.ToCommand:   {"BACKUP_SYNC_CMD"},
	"research":         {"RESEARCH_PRIMARY", "RESEARCH_NEWS", "RESEARCH_DOMAINS", "RESEARCH_CONTACT"},
	"healthchecks":     {"HEALTHCHECKS_CYCLE_URL", "HEALTHCHECKS_BACKUP_URL"},
	"adb":              {"ADB_PATH"},
	"whisper:vulkan":   {"WHISPER_BACKEND", "WHISPER_CPP_PATH", "WHISPER_CPP_MODEL"},
	"scrcpy":           {"SCRCPY_PATH"},
	"singbox":          {"SINGBOX_PATH"},
	"gpu":              {"HARDWARE_DEVICE"},
	"disk":             {"DISK_MIN_FREE_GB", "OUTBOX_RETENTION_DAYS"},
	"ctranslate2":      {"HARDWARE_DEVICE"},
	"tts:kokoro":       {"TTS_PROVIDER"},
	"tts:kokoro:en-GB": {"TTS_PROVIDER"},
	"tts:kokoro:fr-FR": {"TTS_PROVIDER"},
}

// configurableIntegrationKeys are the forms a person sees. The rest of the modules only repeat a check and accept a value.
var configurableIntegrationKeys = func() map[string][]string {
	out := maps.Clone(integrationKeys)
	maps.DeleteFunc(out, func(name string, _ []string) bool {
		return name == "ctranslate2" || strings.HasPrefix(name, "tts:")
	})
	return out
}()

type voiceRow struct {
	RegionCode string        `json:"region_code"`
	Language   string        `json:"language"`
	Edge       *doctor.Check `json:"edge"`
	Piper      *doctor.Check `json:"piper"`
	Kokoro     *doctor.Check `json:"kokoro"`
}

// A missing probe is not a pass. Only engines with an actual probe receive an indicator.
func voiceMatrix(checks []doctor.Check) []voiceRow {
	byName := map[string]*doctor.Check{}
	for i := range checks {
		byName[checks[i].Name] = &checks[i]
	}
	rows := []voiceRow{}
	for _, region := range regions.All() {
		if region.LengthUnit == "chars" {
			continue
		}
		language := region.Locale
		row := voiceRow{RegionCode: region.Code, Language: language, Edge: byName["tts:edge:"+language], Piper: byName["tts:local:"+language],
			Kokoro: byName["tts:kokoro:"+language]}
		if language == "en-US" {
			row.Kokoro = byName["tts:kokoro"]
		}
		rows = append(rows, row)
	}
	return rows
}

func (s *Server) recheck(w http.ResponseWriter, r *http.Request, name string) {
	if _, ok := integrationKeys[name]; !ok {
		writeErr(w, http.StatusBadRequest, errors.New("невідомий модуль"))
		return
	}
	cfg, err := s.loadConfig()
	if err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("перевірте налаштування .env"))
		return
	}
	if _, listed := connectable[name]; listed && connected(cfg, name) {
		got := s.probe(r.Context(), cfg, name) // the same question as «Перевірити» on the card
		s.remember(r.Context(), name, got)
		writeJSON(w, http.StatusOK, map[string]any{"check": s.connection(r.Context(), cfg, name).check(name)})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	check, err := doctor.Recheck(ctx, doctor.DefaultDepsForRoot(s.opts.Root), s.opts.Root, cfg, name)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"check": s.recheckProgram(ctx, cfg, check)})
}
