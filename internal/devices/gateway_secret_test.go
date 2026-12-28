package devices

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"farms/internal/config"
	"farms/internal/db"
)

// The real sing-box needs the logins of the proxies in a file. The file goes as soon as the routes listen, the routes
// keep working with the key that was saved.
func TestGatewayForgetsItsFileAndKeepsTheRoute(t *testing.T) {
	bin, err := filepath.Abs("../../tools/sing-box/sing-box.exe")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(bin); err != nil {
		t.Skip("sing-box не встановлено")
	}
	var used atomic.Value
	// A plain proxy: it answers by itself and remembers who came.
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		used.Store(r.Header.Get("Proxy-Authorization"))
		if r.Method == http.MethodConnect {
			conn, rw, err := w.(http.Hijacker).Hijack()
			if err != nil {
				return
			}
			defer conn.Close()
			_, _ = rw.WriteString("HTTP/1.1 200 OK\r\n\r\n")
			_ = rw.Flush()
			if _, err := http.ReadRequest(rw.Reader); err == nil {
				_, _ = rw.WriteString("HTTP/1.1 200 OK\r\nContent-Length: 2\r\nConnection: close\r\n\r\nok")
				_ = rw.Flush()
			}
			return
		}
		_, _ = io.WriteString(w, "ok")
	}))
	defer upstream.Close()
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := free.Addr().(*net.TCPAddr).Port
	_ = free.Close()

	address, _ := url.Parse(upstream.URL)
	address.User = url.UserPassword("farm", "gateway-marker-77")
	cfg := config.Config{Extras: map[string]string{"PROXY_A": address.String(), "SINGBOX_BIND_HOST": "127.0.0.1"}}
	root := t.TempDir()
	plan, err := BuildSingBoxConfig(root, cfg, []db.AndroidDevice{{ID: "a", ProxyEnvKey: "PROXY_A", WiFiProxyPort: port}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	gw, err := StartSingBox(ctx, bin, plan.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = gw.Stop() }()
	plan.Forget(ctx)
	if _, err := os.Stat(plan.ConfigPath); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("файл із логіном проксі лишився", err)
	}
	through := &url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(port))}
	client := http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{Proxy: http.ProxyURL(through), DisableKeepAlives: true}}
	resp, err := client.Get("http://site.example.test/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if body, _ := io.ReadAll(resp.Body); string(body) != "ok" {
		t.Fatal(resp.Status, string(body))
	}
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte("farm:gateway-marker-77"))
	if got, _ := used.Load().(string); got != want {
		t.Fatal("маршрут працює не з тим ключем")
	}
}
