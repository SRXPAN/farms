// Package audioassets binds optional backing audio to local, explicit permissions.
// No directory scan grants permission and no filename or absolute path enters the DB.
package audioassets

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

type Use struct {
	Kind   string `json:"kind"`
	SHA256 string `json:"sha256"`
	Path   string `json:"-"`
}

type entry struct {
	File                          string `json:"file"`
	SHA256                        string `json:"sha256"`
	CommercialSyncAndDistribution bool   `json:"commercial_sync_and_distribution"`
	Grant
	ConfirmedAt string `json:"confirmed_at,omitempty"`
}

func catalog(root string) ([]entry, error) {
	f, err := os.Open(filepath.Join(root, "data", "assets", "rights.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.New("не вдалося прочитати права на аудіо")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 1<<20+1))
	var entries []entry
	if err != nil || len(data) > 1<<20 || json.Unmarshal(data, &entries) != nil {
		return nil, errors.New("перевірте формат data/assets/rights.json")
	}
	return entries, nil
}

func (e entry) approved(kind string) bool {
	dir, name, ok := strings.Cut(e.File, "/")
	if !ok || dir != kind || !e.CommercialSyncAndDistribution || len(e.SHA256) != 64 || !filepath.IsLocal(name) || strings.ContainsAny(name, "/\\:") {
		return false
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".wav", ".mp3", ".flac", ".ogg", ".m4a", ".aac", ".opus":
		return true
	}
	return false
}

// hash reads the file behind the entry.
func (e entry) hash(root string) (string, bool) {
	base := filepath.Join(root, "data", "assets")
	f, err := os.OpenInRoot(base, filepath.FromSlash(e.File))
	if err != nil {
		return "", false
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil || !stat.Mode().IsRegular() || stat.Size() <= 0 || stat.Size() > 256<<20 {
		return "", false
	}
	hash := sha256.New()
	if _, err = io.Copy(hash, f); err != nil {
		return "", false
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), true
}

func (e entry) verify(root, kind string) (Use, bool) {
	sum, ok := e.hash(root)
	if !ok || !strings.EqualFold(sum, e.SHA256) {
		return Use{}, false
	}
	return Use{kind, sum, filepath.Join(root, "data", "assets", filepath.FromSlash(e.File))}, true
}

// Choose rotates by variant ID, keeping retries deterministic with the same catalog. platforms are the
// places the video goes to: a track limited to one of them is skipped when there are others.
func Choose(root, variant string, transitions bool, platforms ...string) ([]Use, error) {
	entries, err := catalog(root)
	if err != nil || len(entries) == 0 {
		return nil, err
	}
	var uses []Use
	var issues []error
	off := Disabled(root)
	for _, kind := range []string{"music", "sfx"} {
		if kind == "sfx" && !transitions {
			continue
		}
		hash := sha256.Sum256([]byte(variant + ":" + kind))
		start := (int(hash[0])*256 + int(hash[1])) % len(entries)
		for i := range entries {
			e := entries[(start+i)%len(entries)]
			if !e.approved(kind) || off[e.File] || !e.covers(platforms) {
				continue
			}
			if use, ok := e.verify(root, kind); ok {
				uses = append(uses, use)
				break
			}
			issues = append(issues, fmt.Errorf("%s · немає файлу або змінився SHA-256", kind))
		}
	}
	return uses, errors.Join(issues...)
}

// Check revalidates the recorded grants just before manual export or automated upload.
func Check(root, manifest, platform string) error {
	if manifest == "" {
		return nil
	}
	var m struct {
		Audio []Use `json:"audio_assets"`
	}
	if json.Unmarshal([]byte(manifest), &m) != nil {
		return errors.New("пошкоджено маніфест монтажу")
	}
	if len(m.Audio) == 0 {
		return nil
	}
	entries, err := catalog(root)
	if err != nil {
		return err
	}
	off := Disabled(root)
	for _, u := range m.Audio {
		valid := false
		for _, e := range entries {
			if off[e.File] && strings.EqualFold(e.SHA256, u.SHA256) {
				return errors.New("аудіо цього монтажу вимкнено в студії. Увімкніть файл або перерендеріть відео")
			}
			if (u.Kind == "music" || u.Kind == "sfx") && e.approved(u.Kind) && strings.EqualFold(e.SHA256, u.SHA256) {
				if !e.covers([]string{platform}) {
					return errors.New("ліцензія музики цього ролика діє лише на " + strings.Join(e.Platforms, ", ") + ". Перерендеріть відео з іншим треком")
				}
				if _, ok := e.verify(root, u.Kind); ok {
					valid = true
					break
				}
			}
		}
		if !valid {
			return errors.New("права на аудіо не підтверджені для цього монтажу. Перевірте rights.json або перерендеріть відео")
		}
	}
	return nil
}
