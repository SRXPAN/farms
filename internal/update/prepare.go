package update

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"farms/internal/components"
	"farms/internal/db"
)

var errNoProgram = errors.New("готові збірки ставить лише встановлена програма. Цю копію оновлює розробник")

// Import takes an update file from the disk instead of the network. It is checked in the same way.
func (m *Manager) Import(body io.Reader) error {
	if m.Program == "" {
		return errNoProgram
	}
	if st, _ := m.Status(); st.Step != "" {
		return ErrBusy
	}
	name := at(m.Root, "downloads", "import.part")
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return components.DiskError(err)
	}
	defer os.Remove(name)
	out, err := os.Create(name)
	if err != nil {
		return components.DiskError(err)
	}
	_, err = io.Copy(out, body)
	if err = errors.Join(err, out.Close()); err != nil {
		return components.DiskError(err)
	}
	z, err := zip.OpenReader(name)
	if err != nil {
		return ErrDamaged
	}
	defer z.Close()
	raw, err := entry(z, ReleaseName)
	if err != nil {
		return err
	}
	sig, err := entry(z, SignatureName)
	if err != nil {
		return err
	}
	r, err := Open(raw, sig)
	if err != nil {
		return err
	}
	if err := m.fits(context.Background(), r); err != nil {
		return err
	}
	if err := m.room(r); err != nil {
		return err
	}
	kit, err := z.Open(KitName)
	if err != nil {
		return ErrDamaged
	}
	defer kit.Close()
	ready := at(m.Root, "downloads", r.Kit.SHA256) // where the downloader looks for a finished file
	part, err := os.Create(ready + ".part")
	if err != nil {
		return components.DiskError(err)
	}
	_, err = io.Copy(part, io.LimitReader(kit, r.Kit.Size+1))
	if err = errors.Join(err, part.Close()); err != nil {
		_ = os.Remove(ready + ".part")
		if errors.Is(components.DiskError(err), components.ErrNoSpace) {
			return components.DiskError(err)
		}
		return ErrDamaged
	}
	if sum, err := components.Hash(ready + ".part"); err != nil || sum != r.Kit.SHA256 {
		_ = os.Remove(ready + ".part")
		return ErrDamaged
	}
	if err := components.Rename(ready+".part", ready); err != nil {
		return err
	}
	return m.keep(r, raw, sig)
}

func entry(z *zip.ReadCloser, name string) ([]byte, error) {
	f, err := z.Open(name)
	if err != nil {
		return nil, ErrDamaged
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, 1<<20))
	if err != nil {
		return nil, ErrDamaged
	}
	return raw, nil
}

// Prepare loads the version on offer, unpacks it and tries it on a copy of the farm. Nothing in use is changed.
func (m *Manager) Prepare(version string) error {
	_, offer := m.Status()
	switch {
	case m.Program == "":
		return errNoProgram
	case offer == nil || offer.Version != version:
		return errors.New("цієї версії вже немає в пропозиції. Перевірте оновлення ще раз")
	}
	r := *offer
	if err := m.fits(context.Background(), r); err != nil {
		return err
	}
	if err := m.room(r); err != nil {
		return err
	}
	return m.start(StepDownload, func(ctx context.Context) error {
		file := r.kitFile(m.base)
		load := components.NewFetcher(at(m.Root, "downloads"), m.Pause)
		if m.base == "" && load.Have(file) < file.Size {
			return errors.New("файла оновлення вже немає. Виберіть його ще раз")
		}
		m.step(StepDownload, r.Kit.Size)
		archive, err := load.Fetch(ctx, file, m.progress)
		if err != nil {
			return err
		}
		m.step(StepUnpack, 0)
		next := at(m.Root, "next")
		if err := os.RemoveAll(next); err != nil {
			return err
		}
		files, err := components.Unpack(archive, next)
		if err != nil {
			if errors.Is(err, components.ErrNoSpace) {
				return err
			}
			return fmt.Errorf("%w (%v)", ErrDamaged, err)
		}
		if err := CheckKit(next, r.Version, files); err != nil {
			return err
		}
		parts, err := m.fetchParts(ctx, next)
		if err != nil {
			return err
		}
		j := Journal{Kind: KindUpdate, From: m.Installed(), To: r.Version, Files: files, Parts: parts, Changes: r.Changes}
		if err := m.rehearse(ctx, &j); err != nil {
			return err
		}
		_ = os.RemoveAll(at(m.Root, "downloads"))
		return nil
	})
}

// fetchParts loads the parts the new version brings anew into the folder the installer takes them from. The old ones
// stay in use until the new version has proved itself.
func (m *Manager) fetchParts(ctx context.Context, next string) ([]string, error) {
	catalog, err := components.Load(next)
	if err != nil {
		return nil, err
	}
	changed := components.Changed(m.Root, catalog)
	if len(changed) == 0 {
		return nil, nil
	}
	lock, err := db.AcquireDaemonLock(components.InstallLock(m.Root))
	if err != nil {
		return nil, components.ErrBusy
	}
	defer lock.Release()
	load := components.NewFetcher(components.Downloads(m.Root), m.Pause)
	var total, before int64
	var ids []string
	for _, c := range changed {
		total += c.DownloadBytes()
		ids = append(ids, c.ID)
	}
	m.step(StepDownload, total)
	for _, c := range changed {
		for _, f := range c.Files {
			if _, err := load.Fetch(ctx, f, func(have int64) { m.progress(before + have) }); err != nil {
				return nil, fmt.Errorf("«%s»: %w", c.Title, err)
			}
			before += f.Size
		}
	}
	return ids, nil
}

// rehearse tries the program in updates/next on a fresh copy of the working database and writes the plan.
func (m *Manager) rehearse(ctx context.Context, j *Journal) error {
	m.step(StepTrial, 0)
	trial := at(m.Root, "trial.db")
	if err := m.snapshot(ctx, trial); err != nil {
		return err
	}
	defer os.Remove(trial)
	next := at(m.Root, "next")
	if err := Rehearse(ctx, m.Root, next, j.To, trial, m.Patience); err != nil {
		return fmt.Errorf("пробний запуск на копії ферми не вдався, нічого не змінено: %w", err)
	}
	return m.plan(ctx, j)
}

func (m *Manager) snapshot(ctx context.Context, to string) error {
	if err := os.Remove(to); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	_, err := m.Store.Writer().ExecContext(ctx, "VACUUM INTO ?", filepath.ToSlash(to))
	return components.DiskError(err)
}

// plan puts the helper in its place and writes the journal: from now on only the pause of the farm is missing.
func (m *Manager) plan(ctx context.Context, j *Journal) error {
	if err := copyFile(m.Self, Helper(m.Root)); err != nil {
		return err
	}
	j.Phase, j.Program, j.Shell = Ready, m.Program, m.Shell
	if err := ctx.Err(); err != nil {
		return err
	}
	return j.write(m.Root)
}

// Previous is the version before the last update, "" when there is no way back to it.
func (m *Manager) Previous() string {
	if m.Program == "" {
		return ""
	}
	p, err := components.ReadPack(at(m.Root, "previous", "program", components.PackName))
	if err != nil || p.Version == m.Installed() {
		return ""
	}
	return p.Version
}

// Back prepares the return to the version before the last update. The farm keeps its present data: the older program is
// tried on a copy of them in the same way as a new one.
func (m *Manager) Back() error {
	version := m.Previous()
	if version == "" {
		return errors.New("попередньої версії немає")
	}
	return m.start(StepUnpack, func(ctx context.Context) error {
		next := at(m.Root, "next")
		if err := os.RemoveAll(next); err != nil {
			return err
		}
		files, err := saveProgram(at(m.Root, "previous", "program"), next)
		if err != nil {
			return err
		}
		if err := CheckKit(next, version, files); err != nil {
			return err
		}
		return m.rehearse(ctx, &Journal{Kind: KindBack, From: m.Installed(), To: version, Files: files})
	})
}

// Drop gives up a prepared switch.
func (m *Manager) Drop() {
	if _, ok := m.Prepared(); ok {
		_ = os.Remove(journalFile(m.Root))
		_ = os.RemoveAll(at(m.Root, "next"))
	}
}
