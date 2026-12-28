package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"farms/internal/devices"
	"farms/internal/toolchain"
)

// SingBoxRuntime describes the live state of the optional sing-box gateway for /api/maintenance.
type SingBoxRuntime struct {
	Running         bool `json:"running"`
	BinaryInstalled bool `json:"binary_installed"`
	Configured      bool `json:"configured"`
	Routes          int  `json:"routes"`
	listeners       map[string]devices.GatewayRoute
}

// WatchdogRuntime describes the external or in-process 24/7 watchdog heartbeat from logs/watchdog_heartbeat.json.
type WatchdogRuntime struct {
	Active    bool   `json:"active"`
	PID       int    `json:"pid,omitempty"`
	Addr      string `json:"addr,omitempty"`
	LastOKUTC string `json:"last_ok_utc,omitempty"`
	Restarts  int    `json:"restarts"`
}

var singboxStates sync.Map

// One heartbeat loop per server. Serialize replacement, stop and shutdown.
type watchdogState struct {
	mu     sync.Mutex
	stop   func()
	closed bool
}

func (s *Server) shutdownWatchdog() {
	w := &s.watchdog
	w.mu.Lock()
	defer w.mu.Unlock()
	w.closed = true
	if w.stop != nil {
		w.stop()
		w.stop = nil
		_ = s.writeWatchdogHeartbeat(time.Time{})
	}
}

func (s *Server) singboxStatus() SingBoxRuntime {
	var st SingBoxRuntime
	if v, ok := singboxStates.Load(s); ok {
		if live, ok := v.(SingBoxRuntime); ok {
			st = live
		}
	}
	override := ""
	if cfg, err := s.loadConfig(); err == nil {
		if sbCfg, err := cfg.SingBox(); err == nil {
			override = sbCfg.Path
		}
	}
	st.BinaryInstalled = resolveSingBoxBinary(s.opts.Root, override) != ""
	if st.Running {
		st.Configured = st.Routes > 0
		return st
	}
	if devs, err := s.opts.Store.ListProxyDevices(context.Background()); err == nil {
		for _, dev := range devs {
			if strings.TrimSpace(dev.ProxyEnvKey) != "" {
				st.Configured = true
				break
			}
		}
	}
	return st
}

func resolveSingBoxBinary(root, override string) string {
	override = strings.TrimSpace(override)
	if override != "" {
		if !filepath.IsAbs(override) && strings.ContainsAny(override, `/\`) {
			cand := filepath.Join(root, override)
			if st, err := os.Stat(cand); err == nil && !st.IsDir() {
				return cand
			}
		}
		if st, err := os.Stat(override); err == nil && !st.IsDir() {
			if abs, err := filepath.Abs(override); err == nil {
				return abs
			}
			return override
		}
		if p, err := exec.LookPath(override); err == nil {
			return p
		}
		return ""
	}
	p, _, err := toolchain.Resolve(root).LookPath("sing-box")
	if err != nil {
		return ""
	}
	return p
}

func (s *Server) launchSingBox(ctx context.Context) func() {
	noop := func() {}
	cfg, err := s.loadConfig()
	if err != nil {
		return noop
	}
	proxyDevs, err := s.opts.Store.ListProxyDevices(ctx)
	if err != nil {
		return noop
	}
	hasProxy := false
	for _, dev := range proxyDevs {
		if strings.TrimSpace(dev.ProxyEnvKey) != "" {
			hasProxy = true
			break
		}
	}
	if !hasProxy {
		return noop
	}
	sbCfg, err := cfg.SingBox()
	if err != nil {
		s.feed.add("warn", "sing-box: "+err.Error())
		return noop
	}
	binPath := resolveSingBoxBinary(s.opts.Root, sbCfg.Path)
	if binPath == "" {
		return noop
	}
	plan, err := devices.BuildSingBoxConfig(s.opts.Root, cfg, proxyDevs)
	if err != nil {
		s.feed.add("warn", "sing-box: "+err.Error())
		return noop
	}
	if len(plan.Routes) == 0 {
		return noop
	}
	gw, err := devices.StartSingBox(ctx, binPath, plan.ConfigPath)
	if err != nil {
		_ = os.Remove(plan.ConfigPath)
		s.feed.add("warn", "sing-box: "+err.Error())
		return noop
	}
	reading, readDone := context.WithCancel(ctx)
	go plan.Forget(reading)
	state := SingBoxRuntime{Running: true, Routes: len(plan.Routes), listeners: map[string]devices.GatewayRoute{}}
	for _, route := range plan.Routes {
		state.listeners[route.DeviceID] = route
	}
	singboxStates.Store(s, state)
	s.feed.add("info", fmt.Sprintf("sing-box шлюз запущено (%d маршрутів)", len(plan.Routes)))
	return func() {
		readDone()
		singboxStates.Delete(s)
		if err := gw.Stop(); err != nil {
			s.feed.add("warn", "sing-box: "+err.Error())
		}
	}
}

func (s *Server) readWatchdogStatus(now time.Time) WatchdogRuntime {
	raw, err := os.ReadFile(filepath.Join(s.opts.Root, "logs", "watchdog_heartbeat.json"))
	if err != nil {
		return WatchdogRuntime{}
	}
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	var rt WatchdogRuntime
	if err := json.Unmarshal(raw, &rt); err != nil {
		return WatchdogRuntime{}
	}
	rt.Active = false
	if t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(rt.LastOKUTC)); err == nil && now.Sub(t) <= 3*time.Minute {
		rt.Active = true
	}
	return rt
}
