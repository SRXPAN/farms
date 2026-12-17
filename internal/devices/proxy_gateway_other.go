//go:build !windows

package devices

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"sync"
)

// Gateway manages a running sing-box child process on non-Windows platforms.
type Gateway struct {
	mu      sync.Mutex
	cmd     *exec.Cmd
	done    chan struct{}
	stopped bool
}

// StartSingBox launches `<binPath> run -c <cfgPath>`.
func StartSingBox(ctx context.Context, binPath, cfgPath string) (*Gateway, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(binPath) == "" {
		return nil, errors.New("порожній шлях до sing-box")
	}
	if strings.TrimSpace(cfgPath) == "" {
		return nil, errors.New("порожній шлях до конфіга sing-box")
	}
	cmd := exec.Command(binPath, "run", "-c", cfgPath)
	cmd.Env = cleanEnv("")
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	return &Gateway{cmd: cmd, done: done}, nil
}

// Stop terminates the sing-box process if it is still running.
func (g *Gateway) Stop() error {
	if g == nil {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.stopped {
		return nil
	}
	g.stopped = true
	if g.cmd != nil && g.cmd.Process != nil {
		_ = g.cmd.Process.Kill()
		<-g.done
	}
	return nil
}
