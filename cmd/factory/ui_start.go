package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"farms/internal/server"
)

// Respect explicit roots and self-contained test workspaces. Starting bin/factory.exe
// from another shell directory must not silently create a second, empty database.
func uiRoot(cwd, exe string) string {
	hasProject := func(dir string) bool {
		_, dbErr := os.Stat(filepath.Join(dir, "data", "factory.db"))
		_, envErr := os.Stat(filepath.Join(dir, ".env"))
		_, cfgErr := os.Stat(filepath.Join(dir, "config"))
		return dbErr == nil || envErr == nil && cfgErr == nil
	}
	bin := filepath.Dir(exe)
	if strings.EqualFold(filepath.Base(bin), "bin") && !hasProject(cwd) && hasProject(filepath.Dir(bin)) {
		return filepath.Dir(bin)
	}
	return cwd
}

// Distinguish two different local builds even when both share a dirty Git revision.
var executableDigest = sync.OnceValue(func() string {
	path, err := os.Executable()
	if err != nil {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return ""
	}
	return fmt.Sprintf("%x", h.Sum(nil))
})

func uiInstance(root, env, db string, explicitDB bool) string {
	if !explicitDB {
		db = filepath.Join(root, "data", "factory.db")
	}
	if absolute, err := filepath.Abs(db); err == nil {
		db = absolute
	}
	key := filepath.Clean(root) + "\x00" + filepath.Clean(env) + "\x00" + filepath.Clean(db)
	if runtime.GOOS == "windows" {
		key = strings.ToLower(key)
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(key+"\x00"+executableDigest())))
}

type runningUI struct {
	server.BuildInfo
	Version   string `json:"version"`
	Instance  string `json:"workbench_instance"`
	Migration string `json:"db_migration"`
}

// Only probe local listeners, without proxies, redirects, cookies or credentials.
// A response can identify a matching instance but never supplies the browser URL.
func probeUI(url string) (info runningUI, ok bool) {
	client := http.Client{
		Timeout:       900 * time.Millisecond,
		Transport:     &http.Transport{DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Get(url + "api/info")
	if err != nil {
		return info, false
	}
	defer resp.Body.Close()
	return info, resp.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&info) == nil && info.Version != ""
}

func sameUI(url, id string) bool {
	info, ok := probeUI(url)
	return ok && info.Instance == id && info.Version == Version && info.Commit == server.Build().Commit && executableDigest() != ""
}

func buildLabel(version string, b server.BuildInfo) string {
	label := version
	if b.Commit != "" {
		label += " · " + b.Commit
	}
	if b.Modified != nil && *b.Modified {
		label += " (з локальними змінами)"
	}
	return label
}

// findRunningUI explains who owns the scheduler lock: usually an older build in another window.
func findRunningUI(addr string) string {
	host, raw, _ := net.SplitHostPort(addr)
	port, err := strconv.Atoi(raw)
	if err != nil || port == 0 {
		return ""
	}
	if strings.EqualFold(host, "localhost") {
		host = "127.0.0.1"
	}
	for n := port; n <= min(65535, port+5); n++ {
		url := "http://" + net.JoinHostPort(host, strconv.Itoa(n)) + "/"
		if info, ok := probeUI(url); ok {
			return fmt.Sprintf("Працює %s · %s · БД %s. Ця збірка: %s", url, buildLabel(info.Version, info.BuildInfo), info.Migration, buildLabel(Version, server.Build()))
		}
	}
	return ""
}

func bindUI(addr, id string, allowFallback bool) (net.Listener, string, error) {
	if err := server.ValidateLoopbackAddr(addr); err != nil {
		return nil, "", err
	}
	host, raw, _ := net.SplitHostPort(addr)
	if strings.EqualFold(host, "localhost") {
		host = "127.0.0.1"
	}
	port, err := strconv.Atoi(raw)
	if err != nil || port < 0 || port > 65535 {
		return nil, "", fmt.Errorf("некоректний порт %q", raw)
	}
	last := port
	if allowFallback && port != 0 {
		last = min(65535, port+5)
	}
	for n := port; n <= last; n++ {
		target := net.JoinHostPort(host, strconv.Itoa(n))
		ln, listenErr := net.Listen("tcp", target)
		if listenErr == nil {
			return ln, "", nil
		}
		if !errors.Is(listenErr, addrInUse) && !errors.Is(listenErr, os.ErrPermission) {
			return nil, "", listenErr
		}
		url := "http://" + target + "/"
		if sameUI(url, id) {
			return nil, url, nil
		}
	}
	return nil, "", fmt.Errorf("порт %s недоступний. Якщо працює старий Workbench, зупиніть його через Ctrl+C. Для іншої програми на порту вкажіть ui --addr 127.0.0.1:0", addr)
}
