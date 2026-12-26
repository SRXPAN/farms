package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"golang.org/x/sys/windows/svc"

	"farms/internal/events"
)

const (
	daemonServiceName = "FarmWorkbench"
	// The SCM treats a pending service as hung when no newer checkpoint arrives within the hint.
	servicePendingHint = 30 * time.Second
	servicePendingTick = 5 * time.Second
)

// daemonService adapts the console daemon to the Windows service protocol.
type daemonService struct {
	run  func(ctx context.Context, ready func()) int
	tick time.Duration
}

// Execute reports Running only after the daemon is ready. Stop and Shutdown cancel the same
// context as Ctrl+C, and StopPending is refreshed until running jobs have actually finished.
func (d daemonService) Execute(_ []string, requests <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	current := svc.Status{State: svc.StartPending, CheckPoint: 1, WaitHint: uint32(servicePendingHint.Milliseconds())}
	status <- current

	ready := make(chan struct{})
	done := make(chan int, 1)
	var once sync.Once
	go func() { done <- d.run(ctx, func() { once.Do(func() { close(ready) }) }) }()

	ticker := time.NewTicker(d.tick)
	defer ticker.Stop()
	for {
		select {
		case code := <-done:
			return code != 0, uint32(code)
		case <-ready:
			ready = nil
			if current.State == svc.StartPending {
				current = svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
				status <- current
			}
		case <-ticker.C:
			if current.State != svc.Running {
				current.CheckPoint++
				status <- current
			}
		case req := <-requests:
			switch req.Cmd {
			case svc.Interrogate:
				status <- current
			case svc.Stop, svc.Shutdown:
				if current.State == svc.StopPending {
					continue
				}
				current = svc.Status{State: svc.StopPending, CheckPoint: 1, WaitHint: uint32(servicePendingHint.Milliseconds())}
				status <- current
				cancel()
			}
		}
	}
}

// runDaemonService runs the daemon under the SCM. handled is false for a normal console start.
func runDaemonService(args []string) (code int, handled bool) {
	isService, err := svc.IsWindowsService()
	if err != nil || !isService {
		return 0, false
	}
	run := func(ctx context.Context, ready func()) int { return runServiceDaemon(ctx, ready, args) }
	if err := svc.Run(daemonServiceName, daemonService{run: run, tick: servicePendingTick}); err != nil {
		return 1, true
	}
	return 0, true
}

// runServiceDaemon runs the daemon without a console. The SCM starts services in System32, so an
// explicit --root is required, and a fatal error goes to logs/service.log instead of stderr.
func runServiceDaemon(ctx context.Context, ready func(), args []string) int {
	root := serviceRoot(args)
	if root == "" {
		return 2
	}
	if err := os.Chdir(root); err != nil {
		return 1
	}
	var stderr bytes.Buffer
	code := growthRun(ctx, growthHooks{ready: ready, logMirror: io.Discard}, args, io.Discard, &stderr)
	if code != 0 {
		text := fmt.Sprintf("%s exit=%d %s\n", time.Now().UTC().Format(time.RFC3339), code,
			events.NewRedactor().Redact(stderr.String()))
		_ = os.MkdirAll(filepath.Join(root, "logs"), 0o755)
		_ = os.WriteFile(filepath.Join(root, "logs", "service.log"), []byte(text), 0o600)
	}
	return code
}

func serviceRoot(args []string) string {
	fs := flag.NewFlagSet("daemon", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	root := fs.String("root", "", "")
	fs.String("env", "", "")
	if len(args) == 0 || fs.Parse(args[1:]) != nil || !filepath.IsAbs(*root) {
		return ""
	}
	return filepath.Clean(*root)
}
