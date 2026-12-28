package doctor

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"farms/internal/config"
	"farms/internal/vault"
)

// checkNames warns about parameters nobody reads: a slip in a name silently leaves the setting at its default.
func checkNames(cfg config.Config, envPath string) Check {
	c := Check{Name: ".env", Status: StatusOK, Detail: envPath, Required: true}
	unknown := cfg.Unknown()
	if len(unknown) == 0 {
		return c
	}
	var said []string
	for _, name := range slices.Sorted(maps.Keys(unknown)) {
		if like := unknown[name]; like != "" {
			name += " (можливо, " + like + ")"
		}
		said = append(said, name)
	}
	c.Status, c.Detail = StatusWARN, "програма не знає цих параметрів: "+strings.Join(said, ", ")
	return c
}

// checkKeys tells whether the keys of the services are protected and whether this account can open them.
func checkKeys(cfg config.Config, envPath string) Check {
	c := Check{Name: "keys", Status: StatusOK, Detail: "ключів ще немає", Required: true}
	open := len(cfg.OpenSecrets())
	switch {
	case cfg.VaultError() != nil:
		c.Status, c.Detail = StatusFAIL, cfg.VaultError().Error()
	case open > 0:
		c.Status, c.Detail = StatusWARN, fmt.Sprintf("відкритим текстом лежать ключі: %d. Їх можна зашифрувати в «Налаштування → Підключення»", open)
	case vault.Exists(envPath):
		c.Detail = "ключі зашифровано засобами Windows"
	}
	return c
}
