package chaos_toxiproxy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ToxicKind selects the deterministic fault injected by FaultProxy.
type ToxicKind string

const (
	ToxicNone                    ToxicKind = ""
	ToxicLatency                 ToxicKind = "latency"
	ToxicResetBeforeUpstream     ToxicKind = "reset_before_upstream"
	ToxicDropResponseAfterAccept ToxicKind = "drop_response_after_accept"
)

// Toxic configures a fault rule on FaultProxy.
// When Remaining > 0, the toxic fires that many matching requests then clears itself.
// When Remaining <= 0, it stays active until ClearToxic or SetToxic is called.
// When MatchPath is non-empty, only requests whose URL path equals or starts with MatchPath match.
type Toxic struct {
	Kind      ToxicKind
	Delay     time.Duration
	MatchPath string
	Remaining int
}

// ProxyStatsSnapshot holds a point-in-time copy of proxy counters.
type ProxyStatsSnapshot struct {
	TotalRequests       int64
	Forwarded           int64
	LatencyInjected     int64
	ResetBeforeUpstream int64
	DroppedAfterAccept  int64
}

// FaultProxy is a loopback-only pure-Go reverse proxy that injects deterministic network faults.
type FaultProxy struct {
	upstream *url.URL
	client   *http.Client
	listener net.Listener
	server   *http.Server

	mu    sync.Mutex
	toxic Toxic

	totalRequests       atomic.Int64
	forwarded           atomic.Int64
	latencyInjected     atomic.Int64
	resetBeforeUpstream atomic.Int64
	droppedAfterAccept  atomic.Int64
}

// NewFaultProxy starts a loopback fault proxy targeting upstreamURL.
// Non-loopback upstream URLs are rejected so chaos tests never hit real accounts or networks.
func NewFaultProxy(upstreamURL string) (*FaultProxy, error) {
	u, err := url.Parse(strings.TrimSpace(upstreamURL))
	if err != nil {
		return nil, fmt.Errorf("invalid upstream URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("unsupported upstream scheme %q", u.Scheme)
	}
	if !isLoopbackHost(u.Hostname()) {
		return nil, fmt.Errorf("refusing non-loopback upstream host %q", u.Hostname())
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("listen loopback: %w", err)
	}

	p := &FaultProxy{
		upstream: u,
		client: &http.Client{
			Timeout: 10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
			Transport: &http.Transport{
				DisableKeepAlives: true,
			},
		},
		listener: ln,
	}
	p.server = &http.Server{
		Handler:           http.HandlerFunc(p.handle),
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		_ = p.server.Serve(ln)
	}()
	return p, nil
}

// URL returns the local loopback base URL (http://127.0.0.1:<port>).
func (p *FaultProxy) URL() string {
	return "http://" + p.listener.Addr().String()
}

// SetToxic installs or replaces the active fault rule.
func (p *FaultProxy) SetToxic(t Toxic) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.toxic = t
}

// ClearToxic removes any active fault rule so traffic passes through cleanly.
func (p *FaultProxy) ClearToxic() {
	p.SetToxic(Toxic{})
}

// Stats returns a snapshot of proxy traffic and fault injection counters.
func (p *FaultProxy) Stats() ProxyStatsSnapshot {
	return ProxyStatsSnapshot{
		TotalRequests:       p.totalRequests.Load(),
		Forwarded:           p.forwarded.Load(),
		LatencyInjected:     p.latencyInjected.Load(),
		ResetBeforeUpstream: p.resetBeforeUpstream.Load(),
		DroppedAfterAccept:  p.droppedAfterAccept.Load(),
	}
}

// Close shuts down the proxy listener and closes idle upstream connections.
func (p *FaultProxy) Close() error {
	p.client.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err := p.server.Shutdown(ctx)
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		_ = p.server.Close()
		return err
	}
	return nil
}

func (p *FaultProxy) takeToxic(path string) Toxic {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.toxic.Kind == ToxicNone {
		return Toxic{}
	}
	if p.toxic.MatchPath != "" && !strings.HasPrefix(path, p.toxic.MatchPath) {
		return Toxic{}
	}
	active := p.toxic
	if p.toxic.Remaining > 0 {
		p.toxic.Remaining--
		if p.toxic.Remaining == 0 {
			p.toxic = Toxic{}
		}
	}
	return active
}

func (p *FaultProxy) handle(w http.ResponseWriter, r *http.Request) {
	p.totalRequests.Add(1)
	toxic := p.takeToxic(r.URL.Path)

	if toxic.Kind == ToxicResetBeforeUpstream {
		p.resetBeforeUpstream.Add(1)
		resetHijackedConn(w)
		return
	}

	var reqBody []byte
	if r.Body != nil {
		var err error
		reqBody, err = io.ReadAll(io.LimitReader(r.Body, 4<<20))
		_ = r.Body.Close()
		if err != nil {
			http.Error(w, "read request body failed", http.StatusBadRequest)
			return
		}
	}

	if toxic.Kind == ToxicLatency {
		p.latencyInjected.Add(1)
		if toxic.Delay > 0 {
			timer := time.NewTimer(toxic.Delay)
			select {
			case <-timer.C:
			case <-r.Context().Done():
				timer.Stop()
				return
			}
		}
	}

	outURL := *p.upstream
	outURL.Path = r.URL.Path
	outURL.RawPath = r.URL.RawPath
	outURL.RawQuery = r.URL.RawQuery

	upReq, err := http.NewRequestWithContext(r.Context(), r.Method, outURL.String(), bytes.NewReader(reqBody))
	if err != nil {
		http.Error(w, "build upstream request failed", http.StatusBadGateway)
		return
	}
	copyHeaders(upReq.Header, r.Header)
	upReq.Host = p.upstream.Host

	resp, err := p.client.Do(upReq)
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		http.Error(w, "upstream error", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)
	p.forwarded.Add(1)

	if toxic.Kind == ToxicDropResponseAfterAccept {
		p.droppedAfterAccept.Add(1)
		resetHijackedConn(w)
		return
	}

	copyHeaders(w.Header(), resp.Header)
	w.WriteHeader(resp.StatusCode)
	_, _ = w.Write(respBody)
}

func resetHijackedConn(w http.ResponseWriter) bool {
	hj, ok := w.(http.Hijacker)
	if !ok {
		return false
	}
	conn, _, err := hj.Hijack()
	if err != nil {
		return false
	}
	if tcp, ok := conn.(*net.TCPConn); ok {
		_ = tcp.SetLinger(0)
	}
	_ = conn.Close()
	return true
}

func copyHeaders(dst, src http.Header) {
	for k, vals := range src {
		switch strings.ToLower(k) {
		case "connection", "keep-alive", "proxy-authenticate", "proxy-authorization", "te", "trailer", "transfer-encoding", "upgrade":
			continue
		}
		for _, v := range vals {
			dst.Add(k, v)
		}
	}
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
