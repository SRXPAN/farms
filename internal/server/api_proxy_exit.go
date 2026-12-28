package server

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// exitTraceURL answers with the caller's public address and country. Tests point it at a stub.
var exitTraceURL = "https://www.cloudflare.com/cdn-cgi/trace"

type proxyExit struct {
	IP      string `json:"ip"`
	Country string `json:"country"`
}

// probeExit asks the trace service through the proxy itself, so the answer is the address the
// platform will see. A proxy that fails never falls back to a direct connection.
func probeExit(ctx context.Context, raw string) (proxyExit, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "socks5") {
		return proxyExit{}, errors.New("некоректний формат проксі URL")
	}
	transport := &http.Transport{Proxy: http.ProxyURL(u), DisableKeepAlives: true,
		DialContext: (&net.Dialer{Timeout: 6 * time.Second}).DialContext}
	client := http.Client{Transport: transport, Timeout: 12 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, exitTraceURL, nil)
	if err != nil {
		return proxyExit{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return proxyExit{}, errors.New("проксі не з'єдналося з перевіркою IP")
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4097))
	if err != nil || resp.StatusCode != http.StatusOK || len(body) > 4096 {
		return proxyExit{}, errors.New("перевірка IP повернула неповну відповідь")
	}
	var out proxyExit
	for _, line := range strings.Split(string(body), "\n") {
		key, val, _ := strings.Cut(strings.TrimSpace(line), "=")
		switch key {
		case "ip":
			if ip := net.ParseIP(val); ip != nil && ip.IsGlobalUnicast() && !ip.IsPrivate() {
				out.IP = ip.String()
			}
		case "loc":
			out.Country = strings.ToUpper(val)
		}
	}
	if out.IP == "" || len(out.Country) != 2 {
		return proxyExit{}, errors.New("перевірка IP не назвала адресу або країну")
	}
	return out, nil
}

// handleChannelTestProxy checks the channel's proxy end to end: exit address, its country against
// the channel's ГЕО, and remembers the address for the passport.
func (s *Server) handleChannelTestProxy(w http.ResponseWriter, r *http.Request) {
	p, err := s.opts.Store.ChannelPassport(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, missionStatus(err), err)
		return
	}
	if p.ProxyKey == "" {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "detail": "Проксі не задано для каналу"})
		return
	}
	cfg, _ := s.loadConfig()
	raw, ok := cfg.LookupSecret(p.ProxyKey)
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "detail": "Адресу " + p.ProxyKey + " не введено. Додайте її в «Налаштування → Підключення»"})
		return
	}
	start := time.Now()
	exit, err := probeExit(r.Context(), raw)
	ms := time.Since(start).Milliseconds()
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "detail": err.Error()})
		return
	}
	_ = s.opts.Store.RecordProxyIP(context.WithoutCancel(r.Context()), p.ProxyKey, exit.IP, time.Now().UTC())
	want := p.Geo
	if want == "UK" {
		want = "GB"
	}
	geoOK := want == "" || exit.Country == want
	detail := "IP " + exit.IP + " · " + exit.Country
	if !geoOK {
		detail += " · очікувалось " + p.Geo + ": змініть проксі в паспорті каналу"
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": geoOK, "ip": exit.IP, "country": exit.Country, "geo": p.Geo,
		"geo_ok": geoOK, "latency_ms": ms, "detail": detail})
}
