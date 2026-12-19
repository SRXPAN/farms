package devices

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"farms/internal/db"
)

// errProxyConfig marks a phone that names a proxy key but has no gateway address to use it.
var errProxyConfig = errors.New("для пристрою не налаштовано wifi_proxy_host/wifi_proxy_port")

// hostPort is the gateway address of a phone, or errProxyConfig when it is incomplete.
func hostPort(dev db.AndroidDevice) (string, error) {
	host := strings.TrimSpace(dev.WiFiProxyHost)
	if host == "" || dev.WiFiProxyPort <= 0 || dev.WiFiProxyPort > 65535 {
		return "", errProxyConfig
	}
	return fmt.Sprintf("%s:%d", host, dev.WiFiProxyPort), nil
}

// sendProxy sets (or clears, with an empty address) the Wi-Fi proxy. The caller holds the ADB lock.
func sendProxy(ctx context.Context, root, adbBin string, execFn ExecuteFunc, dev db.AndroidDevice, address string) error {
	payload := map[string]any{"action": "clear_proxy", "serial": dev.Serial, "adb_bin": adbBin}
	if address != "" {
		payload["action"], payload["host_port"] = "set_proxy", address
	}
	_, err := execFn(ctx, root, adbBin, nil, nil, proxyJob(payload["action"].(string), dev), payload)
	return err
}

// proxyJob is a safe job ID of at most 64 characters.
func proxyJob(action string, dev db.AndroidDevice) string {
	id := action + "_" + strings.ToLower(dev.ID)
	return id[:min(len(id), 64)]
}

// ensureProxy routes a phone through its gateway right before an upload and reads the setting back.
// A phone without a proxy key is left alone. Any doubt is an error: posting from the wrong country
// is worse than posting later.
func ensureProxy(ctx context.Context, root, adbBin string, execFn ExecuteFunc, dev db.AndroidDevice) error {
	if strings.TrimSpace(dev.ProxyEnvKey) == "" {
		return nil
	}
	address, err := hostPort(dev)
	if err != nil {
		return err
	}
	if err := sendProxy(ctx, root, adbBin, execFn, dev, address); err != nil {
		return err
	}
	data, err := execFn(ctx, root, adbBin, nil, nil, proxyJob("check_proxy", dev), map[string]any{
		"action": "health", "serial": dev.Serial, "host_port": address, "adb_bin": adbBin})
	if err != nil {
		return err
	}
	if matches, _ := data["proxy_matches"].(bool); !matches {
		return errors.New("телефон не підтвердив адресу проксі")
	}
	return nil
}
