package config

import (
	"errors"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// AdapterEnv keeps the same isolated environment for metadata and upload processes.
func AdapterEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(strings.ToUpper(kv), "=")
		if strings.Contains(k, "PROXY") || strings.Contains(k, "TOKEN") || strings.Contains(k, "SECRET") ||
			strings.Contains(k, "PASSWORD") || strings.HasSuffix(k, "_KEY") || k == "DEBUG" || k == "PWDEBUG" {
			continue
		}
		env = append(env, kv)
	}
	return env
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
	raw, ok := c.LookupSecret(key)
	u, err := url.Parse(raw)
	if !ok || err != nil || u.Hostname() == "" || u.RawQuery != "" || u.Fragment != "" || u.Path != "" || strings.ContainsAny(raw, "\r\n\t \"'") ||
		(u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "socks5") {
		return "", errors.New("перевірте налаштування proxy у .env")
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil || port < 1 || port > 65535 {
		return "", errors.New("некоректний порт proxy")
	}
	return raw, nil
}
