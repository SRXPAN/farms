package config

import (
	"errors"
	"strings"
)

// FalAPI returns the address of a fal.ai simulator on this computer, or "" for the real service. The key travels with every
// request, so another computer never becomes the provider.
func (c Config) FalAPI() (string, error) {
	raw := strings.TrimRight(c.Value("FAL_API_URL"), "/")
	if raw != "" && !localServer(raw) {
		return "", errors.New("FAL_API_URL має бути адресою на цьому комп’ютері, наприклад http://127.0.0.1:8099")
	}
	return raw, nil
}
