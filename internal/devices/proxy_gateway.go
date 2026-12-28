package devices

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/orchestrator"
	"farms/internal/vault"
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

	// Ports assigned at enrolment must survive sorting, renames and rescans.
	used := make(map[int]bool)
	for _, dev := range active {
		if port := dev.WiFiProxyPort; port != 0 {
			if used[port] {
				return GatewayPlan{}, errors.New("повторюється порт sing-box")
			}
			used[port] = true
		}
	}
	next := sbCfg.PortBase
	for idx, dev := range active {
		port := dev.WiFiProxyPort
		if port == 0 {
			for used[next] {
				next++
			}
			port = next
			next++
		}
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
	if err := vault.Restrict(cfgPath); err != nil {
		_ = os.Remove(cfgPath)
		return GatewayPlan{}, fmt.Errorf("захист конфіга sing-box: %w", err)
	}
	return GatewayPlan{
		ConfigPath: cfgPath,
		Routes:     routes,
	}, nil
}

// Forget deletes the file with the addresses of the proxies. sing-box reads it once at its start, so the file goes as
// soon as every route listens, or after a while when one of them does not.
func (p GatewayPlan) Forget(ctx context.Context) {
	defer os.Remove(p.ConfigPath)
	until := time.Now().Add(15 * time.Second)
	for _, route := range p.Routes {
		for ctx.Err() == nil && time.Now().Before(until) {
			conn, err := net.DialTimeout("tcp", net.JoinHostPort(route.ListenHost, strconv.Itoa(route.ListenPort)), 200*time.Millisecond)
			if err == nil {
				_ = conn.Close()
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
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
		return db.AndroidDevice{}, errors.New("ADB не встановлено. Вкажіть шлях до нього в «Налаштування → Компоненти і TTS»")
	}
	dev, err := s.Store.GetDevice(ctx, deviceID)
	if err != nil {
		return db.AndroidDevice{}, fmt.Errorf("пристрій %q не знайдено: %w", deviceID, err)
	}
	if dev.Status == "BUSY" {
		return db.AndroidDevice{}, errors.New("пристрій зараз зайнятий (BUSY)")
	}
	address := ""
	if enable {
		if address, err = hostPort(dev); err != nil {
			return db.AndroidDevice{}, err
		}
	}
	release, err := pools.AcquireOrdered(ctx, orchestrator.ADBDeviceLock(dev.Serial))
	if err != nil {
		return db.AndroidDevice{}, err
	}
	defer release()

	if err := sendProxy(ctx, root, adbBin, execFn, dev, address); err != nil {
		return db.AndroidDevice{}, err
	}
	return dev, nil
}
