package server

import (
	"context"
	"errors"
	"net"
	"strconv"
	"sync"
	"time"
)

// Own the gateway for the server lifetime, not the HTTP request lifetime.
type liveGateway struct {
	mu   sync.Mutex
	ctx  context.Context
	stop func()
}

func (s *Server) startSingBoxGateway(ctx context.Context) func() {
	g := &s.gateway
	g.mu.Lock()
	g.ctx = ctx
	g.stop = s.launchSingBox(ctx)
	g.mu.Unlock()
	return func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		if g.stop != nil {
			g.stop()
		}
		g.ctx, g.stop = nil, nil
	}
}

func (s *Server) refreshGateway() error {
	g := &s.gateway
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.ctx == nil || g.ctx.Err() != nil {
		return errors.New("шлюз недоступний")
	}
	if g.stop != nil {
		g.stop()
	}
	g.stop = s.launchSingBox(g.ctx)
	state := s.singboxStatus()
	if !state.Running {
		return errors.New("перевірте sing-box та ключ проксі")
	}
	deadline := time.Now().Add(4 * time.Second)
	for _, route := range state.listeners {
		for {
			conn, err := net.DialTimeout("tcp", net.JoinHostPort(route.ListenHost, strconv.Itoa(route.ListenPort)), 200*time.Millisecond)
			if err == nil {
				_ = conn.Close()
				break
			}
			if time.Now().After(deadline) || g.ctx.Err() != nil {
				return errors.New("порт sing-box недоступний")
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	return nil
}

// reloadGateway restarts a running gateway after a proxy was replaced or removed: sing-box keeps the old address in its
// memory until then.
func (s *Server) reloadGateway() {
	g := &s.gateway
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.ctx == nil || g.ctx.Err() != nil {
		return
	}
	if g.stop != nil {
		g.stop()
	}
	g.stop = s.launchSingBox(g.ctx)
}

func (s *Server) stopSingBoxService() {
	g := &s.gateway
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.stop != nil {
		g.stop()
		g.stop = nil
	}
	singboxStates.Delete(s)
}
