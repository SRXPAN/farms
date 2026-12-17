package config

import (
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"strconv"
	"strings"
)

// SingBoxConfig holds optional local sing-box gateway settings for the Android farm.
type SingBoxConfig struct {
	Path     string
	BindHost string
	PortBase int
}

// SingBox resolves and validates SINGBOX_PATH, SINGBOX_BIND_HOST, and SINGBOX_PORT_BASE.
func (c Config) SingBox() (SingBoxConfig, error) {
	cfg := SingBoxConfig{
		BindHost: "127.0.0.1",
		PortBase: 18100,
	}
	if v, ok := c.LookupSecret("SINGBOX_PATH"); ok {
		cfg.Path = filepath.Clean(v)
	}
	if v, ok := c.LookupSecret("SINGBOX_BIND_HOST"); ok {
		host := strings.TrimSpace(v)
		if !strings.EqualFold(host, "localhost") && net.ParseIP(host) == nil {
			return cfg, fmt.Errorf("SINGBOX_BIND_HOST має бути localhost або IP-адресою, отримано %q", host)
		}
		cfg.BindHost = host
	}
	if raw, ok := c.LookupSecret("SINGBOX_PORT_BASE"); ok {
		port, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil || port < 1024 || port > 60000 {
			return cfg, errors.New("SINGBOX_PORT_BASE має бути цілим числом у межах 1024..60000")
		}
		cfg.PortBase = port
	}
	return cfg, nil
}
