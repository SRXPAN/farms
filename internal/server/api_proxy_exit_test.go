package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The proxy test asks the trace service through the proxy, compares the country with the channel's
// ГЕО and stores the exit address for the passport.
func TestChannelProxyTestChecksExitCountry(t *testing.T) {
	country := "US"
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Host != "trace.test" { // an HTTP proxy receives the absolute target URL
			http.Error(w, "not a proxy request", http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte("fl=1\nip=203.0.114.7\nloc=" + country + "\n"))
	}))
	defer proxy.Close()
	prev := exitTraceURL
	exitTraceURL = "http://trace.test/cdn-cgi/trace"
	defer func() { exitTraceURL = prev }()
	t.Setenv("PROXY_US_1", proxy.URL)

	srv, _, _ := newTestServer(t)
	seedMissionChannel(t, srv)
	h := srv.Handler()
	check := func() map[string]any {
		t.Helper()
		rec := do(t, h, "POST", "/api/channels/acc1/test-proxy", map[string]any{}, nil)
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != 200 {
			t.Fatal(rec.Code, rec.Body.String())
		}
		return out
	}
	if out := check(); out["ok"] != true || out["ip"] != "203.0.114.7" || out["country"] != "US" {
		t.Fatal(out)
	}
	p, err := srv.opts.Store.ChannelPassport(t.Context(), "acc1")
	if err != nil || p.ProxyIP != "203.0.114.7" {
		t.Fatal("the passport shows the confirmed exit address", p.ProxyIP, err)
	}
	country = "DE"
	if out := check(); out["ok"] != false || out["geo_ok"] != false {
		t.Fatal("an exit in another country must fail the check", out)
	}
}
