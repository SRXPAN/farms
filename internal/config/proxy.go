package config

import (
	"errors"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"

	"farms/internal/toolchain"
)

// AdapterEnv returns the minimal allowlisted environment for Python adapters and auxiliary hooks.
func AdapterEnv() []string {
	return toolchain.FilterAllowedEnv(os.Environ())
}

var proxyRef = regexp.MustCompile("^PROXY_[A-Z0-9_]{1,80}$")

// Proxy resolves a bound credential at the last possible moment. A broken reference
// must never silently use the machine's direct connection.
func (c Config) Proxy(key string) (string, error) {
	if key == "" {
		return "", nil
	}
	if !proxyRef.MatchString(key) {
		return "", errors.New("некоректний ключ проксі")
	}
	now, err := c.Live() // a removed proxy must not serve the next step of a cycle that began earlier
	if err != nil {
		return "", errors.New("не вдалося прочитати налаштування proxy")
	}
	raw, ok := now.LookupSecret(key)
	u, err := url.Parse(raw)
	if !ok || err != nil || u.Hostname() == "" || u.RawQuery != "" || u.Fragment != "" || u.Path != "" || strings.ContainsAny(raw, "\r\n\t \"'") ||
		(u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "socks5") {
		return "", errors.New("перевірте проксі у «Налаштування → Підключення»")
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil || port < 1 || port > 65535 {
		return "", errors.New("некоректний порт proxy")
	}
	return raw, nil
}

// IsProxyKey reports whether a name may hold the address of a proxy.
func IsProxyKey(name string) bool { return proxyRef.MatchString(name) }
