package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows/svc"

	"farms/internal/config"
)

type serviceProbe struct {
	t        *testing.T
	requests chan svc.ChangeRequest
	status   chan svc.Status
	exit     chan uint32
}

func startServiceProbe(t *testing.T, run func(context.Context, func()) int) *serviceProbe {
	t.Helper()
	p := &serviceProbe{t: t, requests: make(chan svc.ChangeRequest), status: make(chan svc.Status), exit: make(chan uint32, 1)}
	go func() {
		specific, code := daemonService{run: run, tick: 10 * time.Millisecond}.Execute(nil, p.requests, p.status)
		if specific != (code != 0) {
			t.Errorf("service-specific flag %v does not match exit code %d", specific, code)
		}
		p.exit <- code
	}()
	return p
}

func (p *serviceProbe) next() svc.Status {
	p.t.Helper()
	select {
	case s := <-p.status:
		return s
	case <-time.After(5 * time.Second):
		p.t.Fatal("no status reported")
		return svc.Status{}
	}
}

func (p *serviceProbe) waitState(want svc.State) svc.Status {
	p.t.Helper()
	for {
		if s := p.next(); s.State == want {
			return s
		}
	}
}

// send keeps draining statuses, as the real SCM loop does while a control is delivered.
func (p *serviceProbe) send(cmd svc.Cmd) {
	p.t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case p.requests <- svc.ChangeRequest{Cmd: cmd}:
			return
		case <-p.status:
		case <-deadline:
			p.t.Fatalf("control %d was not accepted", cmd)
		}
	}
}

func (p *serviceProbe) exitCode() uint32 {
	p.t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case code := <-p.exit:
			return code
		case <-p.status:
		case <-deadline:
			p.t.Fatal("service did not exit")
		}
	}
}

func TestDaemonServiceLifecycle(t *testing.T) {
	for name, cmd := range map[string]svc.Cmd{"stop": svc.Stop, "shutdown": svc.Shutdown} {
		t.Run(name, func(t *testing.T) {
			becomeReady, finish := make(chan struct{}), make(chan struct{})
			cancelled := make(chan struct{})
			p := startServiceProbe(t, func(ctx context.Context, ready func()) int {
				<-becomeReady
				ready()
				ready() // must be safe to repeat
				<-ctx.Done()
				close(cancelled)
				<-finish // a running job is still unwinding
				return 0
			})
			first, second := p.next(), p.next()
			if first.State != svc.StartPending || first.Accepts != 0 || first.WaitHint == 0 ||
				second.State != svc.StartPending || second.CheckPoint <= first.CheckPoint {
				t.Fatalf("start must stay pending with growing checkpoints: %+v %+v", first, second)
			}
			close(becomeReady)
			if running := p.waitState(svc.Running); running.Accepts != svc.AcceptStop|svc.AcceptShutdown {
				t.Fatalf("running service accepts %v", running.Accepts)
			}
			p.send(svc.Interrogate)
			if s := p.next(); s.State != svc.Running {
				t.Fatalf("interrogate reported %+v", s)
			}
			select {
			case <-cancelled:
				t.Fatal("daemon context cancelled before a stop request")
			default:
			}

			p.send(cmd)
			stopping := p.waitState(svc.StopPending)
			<-cancelled
			p.send(cmd) // a repeated stop must not restart the sequence
			later := p.waitState(svc.StopPending)
			if stopping.WaitHint == 0 || later.CheckPoint <= stopping.CheckPoint {
				t.Fatalf("stop must report progress: %+v then %+v", stopping, later)
			}
			select {
			case <-p.exit:
				t.Fatal("service exited while the daemon was still finishing")
			default:
			}
			close(finish)
			if code := p.exitCode(); code != 0 {
				t.Fatalf("clean stop exit code %d", code)
			}
		})
	}
}

func TestDaemonServiceStartFailureIsReported(t *testing.T) {
	p := startServiceProbe(t, func(context.Context, func()) int { return 1 })
	for {
		select {
		case s := <-p.status:
			if s.State == svc.Running {
				t.Fatal("failed start reported as Running")
			}
		case code := <-p.exit:
			if code != 1 {
				t.Fatalf("exit code %d", code)
			}
			return
		case <-time.After(5 * time.Second):
			t.Fatal("service did not exit")
		}
	}
}

func TestServiceRootMustBeExplicitAndAbsolute(t *testing.T) {
	root := t.TempDir()
	if got := serviceRoot([]string{"daemon", "--root", root}); got != filepath.Clean(root) {
		t.Fatalf("root %q", got)
	}
	for _, args := range [][]string{nil, {"daemon"}, {"daemon", "--root", "."}, {"daemon", "--nope"}} {
		if got := serviceRoot(args); got != "" {
			t.Fatalf("args %v accepted as %q", args, got)
		}
	}
	if _, handled := runDaemonService([]string{"daemon"}); handled {
		t.Fatal("console process detected as a service")
	}
}

func TestServiceDaemonWritesFatalErrorToLog(t *testing.T) {
	t.Chdir(t.TempDir())
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte("WHISPER_BACKEND=nope\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := runServiceDaemon(context.Background(), func() { t.Error("reported ready") }, []string{"daemon", "--root", root}); code == 0 {
		t.Fatal("broken configuration must fail")
	}
	raw, err := os.ReadFile(filepath.Join(root, "logs", "service.log"))
	if err != nil || !strings.Contains(string(raw), "factory doctor") {
		t.Fatalf("service.log %q err=%v", raw, err)
	}
}

func TestDaemonRunStopsWithContext(t *testing.T) {
	root := t.TempDir()
	example, err := os.ReadFile(filepath.Join("..", "..", ".env.example"))
	if err != nil {
		t.Fatal(err)
	}
	env := strings.Replace(string(example), "\nLLM_API_KEY=", "\nLLM_API_KEY=test", 1)
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte(env), 0o600); err != nil {
		t.Fatal(err)
	}
	if cfg, err := config.Load(filepath.Join(root, ".env")); err != nil || len(cfg.Validate()) > 0 {
		t.Fatalf("test configuration must be valid: %v %v", err, cfg.Validate())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	ready := false
	var stderr strings.Builder
	code := growthRun(ctx, growthHooks{ready: func() { ready = true; cancel() }, logMirror: io.Discard},
		[]string{"daemon", "--root", root}, io.Discard, &stderr)
	if code != 0 || !ready {
		t.Fatalf("code=%d ready=%v stderr=%s", code, ready, stderr.String())
	}
}
