package db

import (
	"errors"
	"net/netip"
	"net/url"
	"strings"
)

// FeedCustom is a feed the operator added by its own RSS or site address.
const FeedCustom = "custom_rss"

const maxFeedURL = 500

// feedProviderSQL reads the provider of a feed (alias f), see 0033_source_settings.sql.
const feedProviderSQL = `CASE WHEN f.custom=1 THEN '` + FeedCustom + `' ELSE f.provider END`

// storedFeedProvider returns the provider column and the custom flag of a feed.
func storedFeedProvider(provider string) (string, int) {
	if provider == FeedCustom {
		return "google_trends_rss", 1
	}
	return provider, 0
}

// CleanFeedURL accepts an RSS or site address of a public host. «example.com/rss» becomes https.
func CleanFeedURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("вкажіть адресу RSS або сайту")
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || len(raw) > maxFeedURL || strings.ContainsAny(raw, " \t\r\n") {
		return "", errors.New("некоректна адреса RSS або сайту")
	}
	u.Scheme, u.Host = strings.ToLower(u.Scheme), strings.ToLower(u.Host)
	host := strings.TrimSuffix(u.Hostname(), ".")
	_, ipErr := netip.ParseAddr(host)
	switch {
	case u.Scheme != "http" && u.Scheme != "https":
		return "", errors.New("адреса має починатися з http:// або https://")
	case u.User != nil:
		return "", errors.New("адреса не може містити логін і пароль")
	case ipErr == nil || !strings.Contains(host, ".") || strings.HasSuffix(host, ".local") ||
		strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".internal"):
		return "", errors.New("потрібна адреса публічного сайту")
	}
	u.Fragment = ""
	return u.String(), nil
}
