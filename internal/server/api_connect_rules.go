package server

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"farms/internal/config"
)

// changesOf leaves only what differs from the present settings. An empty secret means "keep", never "erase".
func changesOf(cfg config.Config, body saveRequest, keys []string) (map[string]string, error) {
	out := map[string]string{}
	for key, value := range body.Values {
		meta, known := fieldMeta(key)
		if !known || !slices.Contains(keys, key) {
			return nil, errors.New("це підключення не має такого поля")
		}
		value = strings.TrimSpace(value)
		if strings.ContainsAny(value, "\r\n\t\x00") || len(value) > 1024 || meta.Secret && key != "BACKUP_SYNC_CMD" && strings.ContainsAny(value, "\"'") {
			return nil, errors.New("«" + meta.Label + "»: зайві символи у значенні")
		}
		if meta.Choices != nil && value != "" && !slices.ContainsFunc(meta.Choices, func(c fieldChoice) bool { return c.Value == value }) {
			return nil, errors.New("«" + meta.Label + "»: оберіть значення зі списку")
		}
		if meta.Secret && value == "" || value == cfg.Value(key) {
			continue
		}
		if config.FixedByProcess(key) {
			return nil, errors.New("«" + meta.Label + "»: " + config.ErrFixedByProcess.Error())
		}
		out[key] = value
	}
	if provider, ok := out["LLM_PROVIDER"]; ok && out["LLM_BASE_URL"] == "" && cfg.LLMProvider != provider {
		out["LLM_BASE_URL"] = "" // the address of the previous service
	}
	pricedFor(cfg, out)
	return out, nil
}

// needsNewKey reports a change that would send a stored key to another address.
func needsNewKey(now, next config.Config, changes map[string]string) string {
	for key, places := range boundTo {
		if _, entered := changes[key]; entered || now.Value(key) == "" || key == "LLM_API_KEY" && next.PrimaryLLM().IsLocal() {
			continue
		}
		if slices.ContainsFunc(places, func(place string) bool { return hostOf(now.Value(place)) != hostOf(next.Value(place)) }) {
			return key
		}
	}
	return ""
}

func hostOf(value string) string {
	if u, err := url.Parse(value); err == nil && u.Host != "" {
		return u.Scheme + "://" + u.Host
	}
	return value
}

// newProblem returns the first complaint about the candidate that the present settings do not have.
func newProblem(now, next config.Config) error {
	if keep := next.BackupKeepCount; keep != now.BackupKeepCount && (keep < 1 || keep > 365) {
		return errors.New("копій може бути від 1 до 365")
	}
	if days := next.OutboxRetentionDays; days != now.OutboxRetentionDays && (days < 1 || days > 36500) {
		return errors.New("зберігати відео можна від 1 дня")
	}
	known := map[string]bool{}
	for _, err := range now.Validate() {
		known[err.Error()] = true
	}
	for _, err := range next.Validate() {
		if !known[err.Error()] {
			return inWords(err)
		}
	}
	if dir := next.Value("META_MEDIA_DIR"); dir != "" && dir != now.Value("META_MEDIA_DIR") {
		if st, err := os.Stat(dir); err != nil || !st.IsDir() || !filepath.IsAbs(dir) {
			return errors.New("такої папки на цьому комп’ютері немає")
		}
	}
	if _, err := next.Digest(); err != nil {
		return inWords(err)
	}
	if _, was := now.Spending(); was == nil {
		if _, err := next.Spending(); err != nil {
			return inWords(err)
		}
	}
	if _, was := now.Telegram(); was == nil {
		if _, err := next.Telegram(); err != nil {
			return inWords(err)
		}
	}
	return nil
}
