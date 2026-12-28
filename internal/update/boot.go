package update

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"farms/internal/toolchain"
)

// Every version starts as "ui --root --package --addr --no-browser", names its address on stdout, answers /api/health
// with the release and stops by a token. The window relies on the same; a later version may not change it.

var address = regexp.MustCompile(`http://127\.0\.0\.1:\d+/`)

// pages must open before a version is trusted: the state, the projects, the queue and the window itself.
var pages = []string{"api/info", "api/brands", "api/accounts", "api/topics", "api/variants", "api/publications", ""}

type health struct {
	OK      bool   `json:"ok"`
	Root    string `json:"root"`
	Release string `json:"release"`
}

// running is a core started by the switch and not by the window.
type running struct {
	cmd   *exec.Cmd
	token string
	url   string
	gone  chan struct{}
	said  *tail
}

// tail keeps the last words of a program: why it did not start.
type tail struct {
	mu   sync.Mutex
	text []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.text = append(t.text, p...); len(t.text) > 16<<10 {
		t.text = bytes.Clone(t.text[len(t.text)-8<<10:])
	}
	return len(p), nil
}

func (t *tail) String() string { t.mu.Lock(); defer t.mu.Unlock(); return string(t.text) }

func (t *tail) last() string {
	lines := strings.Split(strings.TrimSpace(t.String()), "\n")
	return plainLine(strings.TrimSpace(lines[len(lines)-1]))
}

var logField = regexp.MustCompile(`(?:^| )(msg|err)=("(?:[^"\\]|\\.)*"|\S+)`)

// plainLine leaves the message and the reason of a journal line: the buyer reads it on the page.
func plainLine(line string) string {
	if !strings.HasPrefix(line, "time=") {
		return line
	}
	var said []string
	for _, f := range logField.FindAllStringSubmatch(line, -1) {
		text := f[2]
		if s, err := strconv.Unquote(text); err == nil {
			text = s
		}
		said = append(said, text)
	}
	if len(said) == 0 {
		return line
	}
	return strings.Join(said, ": ")
}

// boot starts the core of a program on a farm and waits until it answers.
func boot(ctx context.Context, root, program string, patience time.Duration) (*running, error) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	r := &running{token: hex.EncodeToString(key), gone: make(chan struct{}), said: &tail{}}
	r.cmd = exec.Command(filepath.Join(program, CoreExe), "ui", "--no-browser", "--root", root, "--addr", "127.0.0.1:0", "--package", program)
	r.cmd.Dir = root
	r.cmd.Env = append(toolchain.FilterAllowedEnv(os.Environ()), "FACTORY_SHUTDOWN_TOKEN="+r.token)
	r.cmd.Stdout, r.cmd.Stderr = r.said, r.said
	r.cmd.WaitDelay = 3 * time.Second
	hide(r.cmd)
	if err := r.cmd.Start(); err != nil {
		return nil, fmt.Errorf("нова версія не запускається: %w", err)
	}
	go func() { _ = r.cmd.Wait(); close(r.gone) }()
	deadline := time.After(patience)
	for {
		if r.url == "" {
			r.url = address.FindString(r.said.String())
		}
		if r.url != "" {
			if h, err := askHealth(ctx, r.url); err == nil && h.OK {
				return r, nil
			}
		}
		select {
		case <-ctx.Done():
			r.stop()
			return nil, ctx.Err()
		case <-r.gone:
			return nil, fmt.Errorf("нова версія зупинилася під час запуску: %s", r.said.last())
		case <-deadline:
			r.stop()
			return nil, errors.New("нова версія не відповіла вчасно")
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// stop asks the core to close its database and ends it when it does not listen.
func (r *running) stop() {
	if r.url != "" {
		req, err := http.NewRequest(http.MethodPost, r.url+"api/system/shutdown", nil)
		if err == nil {
			req.Header.Set("X-Factory-UI", "1")
			req.Header.Set("X-Factory-Token", r.token)
			if resp, err := local.Do(req); err == nil {
				_ = resp.Body.Close()
			}
		}
		select {
		case <-r.gone:
			return
		case <-time.After(15 * time.Second):
		}
	}
	_ = r.cmd.Process.Kill()
	<-r.gone
}

// local never leaves this computer: no proxy and no redirect.
var local = &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DisableKeepAlives: true},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func ask(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := local.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err == nil && resp.StatusCode != http.StatusOK {
		err = fmt.Errorf("відповідь %d", resp.StatusCode)
	}
	return raw, err
}

func askHealth(ctx context.Context, url string) (h health, err error) {
	raw, err := ask(ctx, url+"api/health")
	if err == nil {
		err = json.Unmarshal(raw, &h)
	}
	return h, err
}

// inspect reads the projects through the running core, the way the window does.
func inspect(ctx context.Context, url, root, version string) error {
	h, err := askHealth(ctx, url)
	if err != nil || !h.OK {
		return errors.New("нова версія не відповідає")
	}
	if !strings.EqualFold(filepath.Clean(h.Root), filepath.Clean(root)) || h.Release != version {
		return fmt.Errorf("відповіла інша копія програми (%s)", h.Release)
	}
	for _, page := range pages {
		raw, err := ask(ctx, url+page)
		if err != nil || strings.HasPrefix(page, "api/") && !json.Valid(raw) || len(raw) == 0 {
			return fmt.Errorf("нова версія не відкриває /%s", page)
		}
	}
	return nil
}

// Rehearse starts a program on a copy of the farm: it migrates the copy, opens the projects and must keep every one of
// them. The working farm is not touched and the copy has neither keys nor any work to do.
func Rehearse(ctx context.Context, root, program, version, source string, patience time.Duration) error {
	dir := at(root, "rehearsal")
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	copyDB := filepath.Join(dir, "data", "factory.db")
	if err := copyFile(source, copyDB); err != nil {
		return err
	}
	before, err := ReadFarm(ctx, copyDB)
	if err != nil {
		return err
	}
	if err := (Journal{Kind: kindRehearsal, Phase: Verify}).write(dir); err != nil { // the core holds all of its work
		return err
	}
	core, err := boot(ctx, dir, program, patience)
	if err != nil {
		return err
	}
	err = inspect(ctx, core.url, dir, version)
	core.stop()
	if err != nil {
		return err
	}
	after, err := ReadFarm(ctx, copyDB)
	if err != nil {
		return err
	}
	return before.Lost(after)
}
