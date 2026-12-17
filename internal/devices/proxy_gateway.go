package devices

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/orchestrator"
)

// GatewayRoute describes one local sing-box listener mapped to an Android device without exposing secrets.
type GatewayRoute struct {
	DeviceID       string `json:"device_id"`
	Serial         string `json:"serial"`
	Label          string `json:"label"`
	ProxyEnvKey    string `json:"proxy_env_key"`
	ListenHost     string `json:"listen_host"`
	ListenPort     int    `json:"listen_port"`
	UpstreamMasked string `json:"upstream_masked"`
}

// GatewayPlan contains the generated sing-box config path and redacted per-device routes.
type GatewayPlan struct {
	ConfigPath string         `json:"config_path"`
	Routes     []GatewayRoute `json:"routes"`
}

type singBoxConfig struct {
	Log       singBoxLog        `json:"log"`
	Inbounds  []singBoxInbound  `json:"inbounds"`
	Outbounds []singBoxOutbound `json:"outbounds"`
	Route     singBoxRoute      `json:"route"`
}

type singBoxLog struct {
	Level string `json:"level"`
}

type singBoxInbound struct {
	Type       string `json:"type"`
	Tag        string `json:"tag"`
	Listen     string `json:"listen"`
	ListenPort int    `json:"listen_port"`
}

type singBoxTLS struct {
	Enabled bool `json:"enabled"`
}

type singBoxOutbound struct {
	Type       string      `json:"type"`
	Tag        string      `json:"tag"`
	Server     string      `json:"server,omitempty"`
	ServerPort int         `json:"server_port,omitempty"`
	Version    string      `json:"version,omitempty"`
	Username   string      `json:"username,omitempty"`
	Password   string      `json:"password,omitempty"`
	TLS        *singBoxTLS `json:"tls,omitempty"`
}

type singBoxRoute struct {
	Rules []singBoxRule `json:"rules"`
	Final string        `json:"final"`
}

type singBoxRule struct {
	Inbound  []string `json:"inbound"`
	Outbound string   `json:"outbound"`
}

// MaskProxyURL strips userinfo credentials from a proxy URL and replaces them with ***@.
func MaskProxyURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Scheme == "" || u.Host == "" {
		if idx := strings.LastIndex(trimmed, "@"); idx >= 0 {
			if schemeIdx := strings.Index(trimmed, "://"); schemeIdx >= 0 && schemeIdx+3 <= idx {
				return trimmed[:schemeIdx+3] + "***@" + trimmed[idx+1:]
			}
			return "***@" + trimmed[idx+1:]
		}
		return "[redacted]"
	}
	if u.User == nil {
		return u.String()
	}
	u.User = nil
	prefix := u.Scheme + "://"
	return strings.Replace(u.String(), prefix, prefix+"***@", 1)
}

// BuildSingBoxConfig generates an isolated sing-box config under temp/singbox/config.json
// and returns a redacted route plan safe for UI and logs.
func BuildSingBoxConfig(root string, cfg config.Config, devices []db.AndroidDevice) (GatewayPlan, error) {
	sbCfg, err := cfg.SingBox()
	if err != nil {
		return GatewayPlan{}, err
	}

	var active []db.AndroidDevice
	for _, dev := range devices {
		if strings.TrimSpace(dev.ProxyEnvKey) != "" {
			active = append(active, dev)
		}
	}
	if len(active) == 0 {
		return GatewayPlan{Routes: []GatewayRoute{}}, nil
	}

	inbounds := make([]singBoxInbound, 0, len(active))
	outbounds := make([]singBoxOutbound, 0, len(active)+1)
	rules := make([]singBoxRule, 0, len(active))
	routes := make([]GatewayRoute, 0, len(active))

	for idx, dev := range active {
		port := sbCfg.PortBase + idx
		if port < 1 || port > 65535 {
			return GatewayPlan{}, fmt.Errorf("некоректний локальний порт sing-box %d", port)
		}
		key := strings.TrimSpace(dev.ProxyEnvKey)
		safeKey := key
		if strings.ContainsAny(key, ":@/") {
			safeKey = MaskProxyURL(key)
		}
		rawProxy, pErr := cfg.Proxy(key)
		if pErr != nil {
			return GatewayPlan{}, fmt.Errorf("пристрій %s (%s): %w", dev.ID, safeKey, pErr)
		}
		outbound, oErr := buildSingBoxOutbound(fmt.Sprintf("out-%d", idx), rawProxy)
		if oErr != nil {
			return GatewayPlan{}, fmt.Errorf("пристрій %s (%s): %w", dev.ID, safeKey, oErr)
		}

		inTag := fmt.Sprintf("in-%d", idx)
		inbounds = append(inbounds, singBoxInbound{
			Type:       "mixed",
			Tag:        inTag,
			Listen:     sbCfg.BindHost,
			ListenPort: port,
		})
		outbounds = append(outbounds, outbound)
		rules = append(rules, singBoxRule{
			Inbound:  []string{inTag},
			Outbound: outbound.Tag,
		})
		routes = append(routes, GatewayRoute{
			DeviceID:       dev.ID,
			Serial:         dev.Serial,
			Label:          dev.Label,
			ProxyEnvKey:    key,
			ListenHost:     sbCfg.BindHost,
			ListenPort:     port,
			UpstreamMasked: MaskProxyURL(rawProxy),
		})
	}
	outbounds = append(outbounds, singBoxOutbound{Type: "direct", Tag: "direct"})

	doc := singBoxConfig{
		Log:       singBoxLog{Level: "warn"},
		Inbounds:  inbounds,
		Outbounds: outbounds,
		Route: singBoxRoute{
			Rules: rules,
			Final: "direct",
		},
	}
	encoded, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return GatewayPlan{}, fmt.Errorf("серіалізація конфіга sing-box: %w", err)
	}
	encoded = append(encoded, '\n')

	cfgPath := filepath.Join(root, "temp", "singbox", "config.json")
	if err := writeFileAtomic(cfgPath, encoded, 0o600); err != nil {
		return GatewayPlan{}, fmt.Errorf("запис конфіга sing-box: %w", err)
	}
	return GatewayPlan{
		ConfigPath: cfgPath,
		Routes:     routes,
	}, nil
}

func buildSingBoxOutbound(tag, rawProxy string) (singBoxOutbound, error) {
	u, err := url.Parse(rawProxy)
	if err != nil {
		return singBoxOutbound{}, errors.New("некоректний URL проксі")
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil || port < 1 || port > 65535 {
		return singBoxOutbound{}, errors.New("некоректний порт проксі")
	}
	out := singBoxOutbound{
		Tag:        tag,
		Server:     u.Hostname(),
		ServerPort: port,
	}
	switch u.Scheme {
	case "http":
		out.Type = "http"
	case "https":
		out.Type = "http"
		out.TLS = &singBoxTLS{Enabled: true}
	case "socks5":
		out.Type = "socks"
		out.Version = "5"
	default:
		return singBoxOutbound{}, errors.New("непідтримувана схема проксі")
	}
	if u.User != nil {
		out.Username = u.User.Username()
		out.Password, _ = u.User.Password()
	}
	return out, nil
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	part := path + ".part"
	f, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(part)
		return err
	}
	if err := f.Chmod(mode); err != nil {
		_ = f.Close()
		_ = os.Remove(part)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(part)
		return err
	}
	return os.Rename(part, path)
}

// SetDeviceWiFiProxy applies or clears the global Android Wi-Fi HTTP proxy on the device via ADB.
func (s *Service) SetDeviceWiFiProxy(ctx context.Context, deviceID string, enable bool) (db.AndroidDevice, error) {
	root, pools, execFn, _ := s.initDefaults()
	adbBin, _ := ToolAvailability(root, s.Config)
	if adbBin == "" && s.Execute == nil {
		return db.AndroidDevice{}, errors.New("ADB не встановлено: додайте platform-tools у PATH або ADB_PATH у .env")
	}
	dev, err := s.Store.GetDevice(ctx, deviceID)
	if err != nil {
		return db.AndroidDevice{}, fmt.Errorf("пристрій %q не знайдено: %w", deviceID, err)
	}
	if dev.Status == "BUSY" {
		return db.AndroidDevice{}, errors.New("пристрій зараз зайнятий (BUSY)")
	}
	host := strings.TrimSpace(dev.WiFiProxyHost)
	if enable && (host == "" || dev.WiFiProxyPort <= 0 || dev.WiFiProxyPort > 65535) {
		return db.AndroidDevice{}, errors.New("для пристрою не налаштовано wifi_proxy_host/wifi_proxy_port")
	}
	release, err := pools.AcquireOrdered(ctx, orchestrator.ADBDeviceLock(dev.Serial))
	if err != nil {
		return db.AndroidDevice{}, err
	}
	defer release()

	payload := map[string]any{
		"action":  "clear_proxy",
		"serial":  dev.Serial,
		"adb_bin": adbBin,
	}
	jobID := "clear_proxy_" + strings.ToLower(dev.ID)
	if enable {
		payload["action"] = "set_proxy"
		payload["host_port"] = fmt.Sprintf("%s:%d", host, dev.WiFiProxyPort)
		jobID = "set_proxy_" + strings.ToLower(dev.ID)
	}
	if len(jobID) > 64 {
		jobID = jobID[:64]
	}
	if _, err := execFn(ctx, root, adbBin, nil, nil, jobID, payload); err != nil {
		return db.AndroidDevice{}, err
	}
	return dev, nil
}
