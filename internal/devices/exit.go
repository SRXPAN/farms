package devices

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"farms/internal/db"
)

// VerifyExit verifies the gateway, not all apps on Android. Never fall back to a
// direct connection. Only the gateway's public address is visible to the probe.
func VerifyExit(ctx context.Context, dev db.AndroidDevice) (string, error) {
	addr, err := hostPort(dev)
	if err != nil || dev.ProxyEnvKey == "" {
		return "", errProxyConfig
	}
	transport := &http.Transport{Proxy: http.ProxyURL(&url.URL{Scheme: "http", Host: addr}), DisableKeepAlives: true}
	client := http.Client{Transport: transport, Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://www.cloudflare.com/cdn-cgi/trace", nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", errors.New("шлюз не підтвердив вихідний IP")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", errors.New("перевірка IP недоступна")
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4097))
	if err != nil || len(raw) > 4096 {
		return "", errors.New("неповна відповідь перевірки IP")
	}
	return verifyRegion(string(raw), dev.GeoTag)
}

func verifyRegion(trace, region string) (string, error) {
	var ip net.IP
	var loc string
	for _, line := range strings.Split(trace, "\n") {
		key, val, _ := strings.Cut(strings.TrimSpace(line), "=")
		switch key {
		case "ip":
			ip = net.ParseIP(val)
		case "loc":
			loc = val
		}
	}
	if region == "UK" {
		region = "GB"
	}
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || len(region) != 2 || loc != region {
		return "", errors.New("IP або регіон шлюзу не підтверджено")
	}
	return ip.String(), nil
}
