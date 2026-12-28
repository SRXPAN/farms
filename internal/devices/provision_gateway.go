package devices

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"farms/internal/db"
	"farms/internal/toolchain"
)

func (s *Service) reserveRoute(ctx context.Context, run *setupSession, region, key string) error {
	cfg, err := s.Config.SingBox()
	if err != nil {
		return errors.New("перевірте налаштування sing-box")
	}
	host := cfg.BindHost
	if strings.EqualFold(host, "localhost") {
		host = "127.0.0.1"
	}
	ip := net.ParseIP(host)
	if ip.To4() == nil || strings.Contains(host, ":") || ip.IsUnspecified() || (ip.IsLoopback() && host != "127.0.0.1") {
		return errors.New("вкажіть 127.0.0.1 або доступну IPv4-адресу ПК для sing-box")
	}
	devices, err := s.Store.ListProxyDevices(ctx)
	if err != nil {
		return err
	}
	used := make(map[int]bool)
	raw, _ := s.Config.Proxy(key)
	for _, other := range devices {
		if other.ID == run.dev.ID {
			continue
		}
		proxy, _ := s.Config.Proxy(other.ProxyEnvKey)
		if other.ProxyEnvKey == key || proxy == raw {
			return errors.New("цей проксі вже призначено іншому телефону")
		}
		used[other.WiFiProxyPort] = true
	}
	// A re-run can keep its own live gateway. For new routes exclude both
	// reserved DB ports and listeners owned by other processes.
	port := run.dev.WiFiProxyPort
	if port < cfg.PortBase || used[port] || run.dev.ProxyEnvKey != key || run.dev.WiFiProxyHost != host {
		probe, err := net.Listen("tcp4", net.JoinHostPort(host, "0"))
		if err != nil {
			return errors.New("адреса шлюзу недоступна на цьому ПК")
		}
		_ = probe.Close()
		port = 0
		for candidate := cfg.PortBase; candidate <= 65535; candidate++ {
			if used[candidate] {
				continue
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			ln, err := net.Listen("tcp4", net.JoinHostPort(host, strconv.Itoa(candidate)))
			if err != nil {
				continue
			}
			_ = ln.Close()
			port = candidate
			break
		}
	}
	if port == 0 {
		return errors.New("немає вільного порту шлюзу")
	}
	if err = s.Store.BeginProvision(ctx, run.dev.ID, region, key, host, port, run.now); err != nil {
		return err
	}
	run.dev.GeoTag, run.dev.ProxyEnvKey, run.dev.WiFiProxyHost, run.dev.WiFiProxyPort = region, key, host, port
	return nil
}

// The workbench owns the long-running gateway. A standalone CLI command can
// reuse its device's listener, or run one temporary route in an isolated folder.
func (s *Service) openGateway(ctx context.Context, dev db.AndroidDevice, refresh func() error) (func(), error) {
	noop := func() {}
	if refresh != nil {
		return noop, refresh()
	}
	address, err := hostPort(dev)
	if err != nil {
		return nil, err
	}
	listening := func() bool {
		d := net.Dialer{Timeout: 200 * time.Millisecond}
		conn, err := d.DialContext(ctx, "tcp", address)
		if err != nil {
			return false
		}
		_ = conn.Close()
		return true
	}
	if listening() {
		return noop, nil
	}
	cfg, err := s.Config.SingBox()
	if err != nil {
		return nil, err
	}
	root, _, _, _ := s.initDefaults()
	override := cfg.Path
	if override != "" && !filepath.IsAbs(override) {
		local := filepath.Join(root, override)
		if st, err := os.Stat(local); err == nil && st.Mode().IsRegular() {
			override = local
		}
	}
	bin := resolveExecutable(toolchain.Resolve(root), "sing-box", override)
	if bin == "" {
		return nil, errors.New("не знайдено sing-box")
	}
	tmp, err := os.MkdirTemp("", "factory-gateway-")
	if err != nil {
		return nil, err
	}
	var gw *Gateway
	cleanup := func() {
		_ = gw.Stop()
		_ = os.RemoveAll(tmp)
	}
	plan, err := BuildSingBoxConfig(tmp, s.Config, []db.AndroidDevice{dev})
	if err == nil {
		gw, err = StartSingBox(ctx, bin, plan.ConfigPath)
	}
	if err != nil {
		cleanup()
		return nil, err
	}
	deadline := time.Now().Add(4 * time.Second)
	for ctx.Err() == nil && time.Now().Before(deadline) {
		if listening() {
			_ = os.Remove(plan.ConfigPath)
			return cleanup, nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	cleanup()
	return nil, errors.New("шлюз недоступний")
}
