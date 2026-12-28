package server

import (
	"errors"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"farms/internal/config"
	"farms/internal/vault"
)

func sortedKeys(m map[string]string) []string { return slices.Sorted(maps.Keys(m)) }

// connectionName is the word for the journal. It names the service, never a value.
func connectionName(module string) string {
	if name, ok := strings.CutPrefix(module, proxyModule); ok {
		return name
	}
	if name, ok := map[string]string{"llm": "модель тексту", "llm:local": "запасна модель", "llm:limits": "межі витрат", "voice": "озвучка", "stocks:pexels": "Pexels", "stocks:pixabay": "Pixabay", alwaysOn: "Wikimedia Commons",
		"bgutil:pot": "помічник YouTube", "tracker": "трекер", "meta:instagram": "Instagram", "meta:threads": "Threads", "telegram": "Telegram",
		"backup:plan": "розклад копій", "backup:copy": "копія в папці", "backup:sync": "власна команда копій", "backup:restic": "restic", "local": "копія на цьому комп’ютері", "research": "дослідження тем", "healthchecks": "Healthchecks"}[module]; ok {
		return name
	}
	return module
}

// handleVault moves the keys between .env and the protected storage. Every step is asked for by the owner.
func (s *Server) handleVault(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Action string `json:"action"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.connectMu.Lock()
	defer s.connectMu.Unlock()
	var moved []string
	var err error
	message := ""
	switch body.Action {
	case "protect":
		moved, err = config.Protect(s.opts.EnvPath)
		message = "Ключі захищено"
	case "unprotect":
		moved, err = config.Unprotect(s.opts.EnvPath)
		message = "Ключі повернуто у відкритий файл"
	case "service-on", "service-off":
		on := body.Action == "service-on"
		var unlock func()
		if unlock, err = vault.Lock(s.opts.EnvPath); err == nil {
			err = vault.ShareWithService(s.opts.EnvPath, on)
			unlock()
		}
		message = map[bool]string{true: "Фонова служба може користуватися ключами", false: "Фонова служба більше не має ключів"}[on]
	case "start-over":
		err = vault.SetAside(s.opts.EnvPath)
		message = "Введіть ключі заново. Старий файл збережено"
	default:
		err = errors.New("невідома дія")
	}
	if err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	cfg, err := s.loadConfig()
	if err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	s.bot.Refresh()
	s.feed.add("info", message)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": message, "moved": len(moved), "vault": s.vaultView(cfg)})
}

var paramInText = regexp.MustCompile(`\b[A-Z][A-Z0-9]*_[A-Z0-9_]+\b`)

// inWords puts the label of a field in place of the name of its parameter.
func inWords(err error) error {
	return errors.New(paramInText.ReplaceAllStringFunc(err.Error(), func(key string) string {
		if meta, ok := fieldMeta(key); ok {
			return "«" + meta.Label + "»"
		}
		return key
	}))
}
