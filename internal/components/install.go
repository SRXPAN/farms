package components

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"farms/internal/runner"
	"farms/internal/toolchain"
)

// An environment made here carries runner.EnvMarker: the runner starts such an adapter with its own Python, without uv.

const checkTimeout = 3 * time.Minute // the first start of a fresh program is slow: the antivirus reads it whole

func (m *Manager) stageDir() string {
	return filepath.Join(m.root, filepath.FromSlash(stateDir), "stage")
}

func (m *Manager) downloads() string {
	return filepath.Join(m.root, filepath.FromSlash(stateDir), "downloads")
}

func (m *Manager) python() string {
	for _, c := range m.catalog.Components {
		if c.ID == "python" {
			return filepath.Join(m.root, filepath.FromSlash(c.Target), "python.exe")
		}
	}
	return ""
}

// install brings one component from its verified files to its place. Nothing below Target changes before the new part has
// been unpacked and has started once.
func (m *Manager) install(ctx context.Context, c Component, progress func(done int64)) error {
	var done int64
	archives := make([]string, len(c.Files))
	for i, f := range c.Files {
		name, err := m.loader.fetch(ctx, f, func(have int64) { progress(done + have) })
		if err != nil {
			return err
		}
		archives[i] = name
		done += f.Size
		progress(done)
	}
	m.phase(c.ID, PhaseUnpack)
	stage := filepath.Join(m.stageDir(), c.ID)
	if err := os.RemoveAll(stage); err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	if err := os.MkdirAll(stage, 0o755); err != nil {
		return diskError(err)
	}
	files, err := m.assemble(ctx, c, archives, stage)
	if err != nil {
		return err
	}
	m.phase(c.ID, PhaseCheck)
	if err := m.firstRun(ctx, c, stage); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	target := filepath.Join(m.root, filepath.FromSlash(c.Target))
	if c.Kind == KindFiles {
		for _, f := range c.Files {
			if err := swap(filepath.Join(stage, f.Name), filepath.Join(target, f.Name)); err != nil {
				return err
			}
		}
	} else if err := swap(stage, target); err != nil {
		return err
	}
	return m.writeState(installed{ID: c.ID, Version: c.Version, Fingerprint: c.Fingerprint(), InstalledAt: time.Now().UTC(), Files: files})
}

func (m *Manager) assemble(ctx context.Context, c Component, archives []string, stage string) ([]placed, error) {
	var files []placed
	switch c.Kind {
	case KindFiles:
		for i, f := range c.Files {
			r, err := os.Open(archives[i])
			if err != nil {
				return nil, err
			}
			item, err := write(stage, f.Name, r)
			_ = r.Close()
			if err != nil {
				return nil, err
			}
			files = append(files, item)
		}
		return files, nil
	case KindPythonEnv:
		if _, err := os.Stat(m.python()); err != nil {
			return nil, errors.New("спершу встановіть Python")
		}
		if out, err := m.run(ctx, m.python(), "-I", "-m", "venv", "--without-pip", stage); err != nil {
			return nil, fmt.Errorf("середовище Python не створено: %w %s", err, out)
		}
		for _, name := range []string{"pyvenv.cfg", "Scripts/python.exe"} {
			full := filepath.Join(stage, filepath.FromSlash(name))
			sum, err := hashFile(full)
			if err != nil {
				return nil, err
			}
			info, err := os.Stat(full)
			if err != nil {
				return nil, err
			}
			files = append(files, placed{Path: name, Size: info.Size(), SHA256: sum})
		}
	}
	for i, f := range c.Files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		where := wheelPlace
		if c.Kind == KindArchive {
			where = archivePlace(f)
		}
		items, err := unpack(archives[i], stage, where)
		if err != nil {
			return nil, err
		}
		if len(items) == 0 || len(f.Pick) > 0 && len(items) != len(f.Pick) {
			return nil, errors.New("в архіві немає потрібних файлів")
		}
		files = append(files, items...)
	}
	if c.Kind == KindPythonEnv {
		item, err := write(stage, runner.EnvMarker, strings.NewReader(fmt.Sprintf(`{"id":%q,"version":%q}`, c.ID, c.Version)))
		if err != nil {
			return nil, err
		}
		files = append(files, item)
	}
	return files, nil
}

// firstRun starts the unpacked part once: a library Windows lacks is found here and not in the middle of a video.
func (m *Manager) firstRun(ctx context.Context, c Component, stage string) error {
	if len(c.Check) == 0 {
		return nil
	}
	program := filepath.Join(stage, filepath.FromSlash(c.Check[0]))
	if c.Kind == KindPythonEnv { // compiled once here, the first video does not wait for it
		_, _ = m.run(ctx, program, "-I", "-m", "compileall", "-q", "-j", "0", filepath.Join(stage, filepath.FromSlash(sitePackages)))
	}
	out, err := m.run(ctx, program, c.Check[1:]...)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("«%s» не запускається на цьому комп’ютері: %s", c.Title, lastLine(out, err))
	}
	return nil
}

func (m *Manager) run(ctx context.Context, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(toolchain.FilterAllowedEnv(os.Environ()), "PYTHONUTF8=1", "PYTHONIOENCODING=utf-8")
	cmd.WaitDelay = 3 * time.Second
	hideWindow(cmd)
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func lastLine(out string, err error) string {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if last := strings.TrimSpace(lines[len(lines)-1]); last != "" {
		return last
	}
	return err.Error()
}
