package config

import (
	"errors"
	"fmt"
	"net/url"
)

// PotProviderURL resolves and validates optional YTDLP_POT_PROVIDER_URL (bgutil HTTP PO-token provider).
// Empty values are allowed and indicate the provider is disabled.
func (c Config) PotProviderURL() (string, error) {
	raw, ok := c.LookupSecret("YTDLP_POT_PROVIDER_URL")
	if !ok || raw == "" {
		return "", nil
	}
	if err := validateHTTPURL(raw); err != nil {
		return "", fmt.Errorf("YTDLP_POT_PROVIDER_URL: %w", err)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("YTDLP_POT_PROVIDER_URL: %w", err)
	}
	if u.User != nil {
		return "", errors.New("YTDLP_POT_PROVIDER_URL: URL не повинен містити облікових даних")
	}
	return raw, nil
}
