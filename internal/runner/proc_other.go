//go:build !windows

package runner

import (
	"fmt"
	"io"
	"os/exec"
	"sync"
	"syscall"
)

type managedProc struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.ReadCloser
	stderr io.ReadCloser

	killMu sync.Mutex
	killed bool
}

func spawnManaged(argv []string, workdir string, env []string) (*managedProc, error) {
	if len(argv) == 0 {
		return nil, fmt.Errorf("порожня команда запуску")
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = workdir
	if len(env) > 0 {
		cmd.Env = env
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &managedProc{
		cmd:    cmd,
		stdin:  stdin,
		stdout: stdout,
		stderr: stderr,
	}, nil
}

func (p *managedProc) PID() int              { return p.cmd.Process.Pid }
func (p *managedProc) Stdin() io.WriteCloser { return p.stdin }
func (p *managedProc) Stdout() io.ReadCloser { return p.stdout }
func (p *managedProc) Stderr() io.ReadCloser { return p.stderr }

func (p *managedProc) KillTree() error {
	p.killMu.Lock()
	defer p.killMu.Unlock()
	if p.killed || p.cmd.Process == nil {
		return nil
	}
	p.killed = true
	return syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL)
}

func (p *managedProc) Wait() (int, error) {
	err := p.cmd.Wait()
	if err == nil {
		return 0, nil
	}
	if exitErr, ok := err.(*exec.ExitError); ok {
		return exitErr.ExitCode(), err
	}
	return -1, err
}
