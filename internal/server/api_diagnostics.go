package server

import (
	"context"
	"errors"
	"net/http"
	"time"

	"farms/internal/doctor"
	"farms/internal/regions"
)

// Only configurable .env integrations carry edit hints for the Diagnostics UI.
var configurableIntegrationKeys = map[string][]string{
	"llm":            {"LLM_API_KEY"},
	"stocks:pexels":  {"PEXELS_API_KEY"},
	"stocks:pixabay": {"PIXABAY_API_KEY"},
	"bgutil:pot":     {"YTDLP_POT_PROVIDER_URL"},
	"tracker":        {"TRACKER_ORIGIN", "TRACKER_PULL_TOKEN"},
	"meta:instagram": {"META_ACCESS_TOKEN", "IG_USER_ID"},
	"meta:threads":   {"META_ACCESS_TOKEN", "THREADS_USER_ID"},
	"telegram":       {"TELEGRAM_BOT_TOKEN", "TELEGRAM_CHAT_ID"},
	"backup:sync":    {"BACKUP_SYNC_CMD"},
	"backup:restic":  {"RESTIC_REPOSITORY", "RESTIC_PASSWORD_FILE"},
	"research":       {"RESEARCH_PRIMARY", "RESEARCH_NEWS", "RESEARCH_DOMAINS", "RESEARCH_CONTACT"},
	"healthchecks":   {"HEALTHCHECKS_CYCLE_URL", "HEALTHCHECKS_BACKUP_URL"},
	"adb":            {"ADB_PATH"},
	"whisper:vulkan": {"WHISPER_BACKEND", "WHISPER_CPP_PATH", "WHISPER_CPP_MODEL"},
	"scrcpy":         {"SCRCPY_PATH"},
	"singbox":        {"SINGBOX_PATH"},
}

// Re-check endpoint also covers runtime environment checks without exposing them as editable .env keys.
var integrationKeys = map[string][]string{
	"llm":              {"LLM_API_KEY"},
	"stocks:pexels":    {"PEXELS_API_KEY"},
	"stocks:pixabay":   {"PIXABAY_API_KEY"},
	"bgutil:pot":       {"YTDLP_POT_PROVIDER_URL"},
	"tracker":          {"TRACKER_ORIGIN", "TRACKER_PULL_TOKEN"},
	"meta:instagram":   {"META_ACCESS_TOKEN", "IG_USER_ID"},
	"meta:threads":     {"META_ACCESS_TOKEN", "THREADS_USER_ID"},
	"telegram":         {"TELEGRAM_BOT_TOKEN", "TELEGRAM_CHAT_ID"},
	"backup:sync":      {"BACKUP_SYNC_CMD"},
	"backup:restic":    {"RESTIC_REPOSITORY", "RESTIC_PASSWORD_FILE"},
	"research":         {"RESEARCH_PRIMARY", "RESEARCH_NEWS", "RESEARCH_DOMAINS", "RESEARCH_CONTACT"},
	"healthchecks":     {"HEALTHCHECKS_CYCLE_URL", "HEALTHCHECKS_BACKUP_URL"},
	"adb":              {"ADB_PATH"},
	"whisper:vulkan":   {"WHISPER_BACKEND", "WHISPER_CPP_PATH", "WHISPER_CPP_MODEL"},
	"scrcpy":           {"SCRCPY_PATH"},
	"singbox":          {"SINGBOX_PATH"},
	"gpu":              {"HARDWARE_DEVICE"},
	"disk":             {"DISK_MIN_FREE_GB"},
	"ctranslate2":      {"HARDWARE_DEVICE"},
	"tts:kokoro":       {"TTS_PROVIDER"},
	"tts:kokoro:en-GB": {"TTS_PROVIDER"},
	"tts:kokoro:fr-FR": {"TTS_PROVIDER"},
}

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
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	check, err := doctor.Recheck(ctx, doctor.DefaultDepsForRoot(s.opts.Root), s.opts.Root, cfg, name)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"check": check})
}
