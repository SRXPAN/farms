package audioassets

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Grant is what the owner confirms about one track. Platforms limits where it may appear, for example
// the YouTube Audio Library covers YouTube only. Empty means everywhere.
type Grant struct {
	License   string   `json:"license"`
	Title     string   `json:"title,omitempty"`
	Author    string   `json:"author,omitempty"`
	Source    string   `json:"source,omitempty"`
	Platforms []string `json:"platforms,omitempty"`
}

// Licenses are the grounds the owner can choose from, with the platforms each one covers.
var Licenses = map[string][]string{"cc0": nil, "own": nil, "purchased": nil, "youtube_audio_library": {"youtube"}}

var grantsMu sync.Mutex

// SaveGrant binds the confirmation to the exact bytes of the file. Other entries stay untouched.
func SaveGrant(root, kind, file string, g Grant, now time.Time) error {
	platforms, known := Licenses[g.License]
	if !known {
		return errors.New("оберіть підставу використання")
	}
	g.Platforms = platforms
	e := entry{File: kind + "/" + file, SHA256: strings.Repeat("0", 64), CommercialSyncAndDistribution: true, Grant: g, ConfirmedAt: now.UTC().Format(time.RFC3339)}
	if (kind != "music" && kind != "sfx") || !e.approved(kind) {
		return errors.New("права записуються лише для музики й звуків")
	}
	sum, ok := e.hash(root)
	if !ok {
		return errors.New("файл не знайдено")
	}
	e.SHA256 = sum
	return rewrite(root, e.File, &e)
}

// DropGrant withdraws the confirmation of a file.
func DropGrant(root, kind, file string) error { return rewrite(root, kind+"/"+file, nil) }

func rewrite(root, file string, add *entry) error {
	grantsMu.Lock()
	defer grantsMu.Unlock()
	if _, err := catalog(root); err != nil { // a damaged file is repaired by hand, never overwritten
		return err
	}
	path := filepath.Join(root, "data", "assets", "rights.json")
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var rows []json.RawMessage
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &rows); err != nil {
			return err
		}
	}
	before := len(rows)
	rows = slices.DeleteFunc(rows, func(r json.RawMessage) bool {
		var e entry
		return json.Unmarshal(r, &e) == nil && e.File == file
	})
	if add == nil && len(rows) == before {
		return nil
	}
	if add != nil {
		one, err := json.Marshal(add)
		if err != nil {
			return err
		}
		rows = append(rows, one)
	}
	if rows == nil {
		rows = []json.RawMessage{}
	}
	out, err := json.MarshalIndent(rows, "", " ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(path+".part", out, 0o600); err != nil {
		return err
	}
	return os.Rename(path+".part", path)
}

// Grants returns the valid confirmations of one kind by file name.
func Grants(root, kind string) map[string]Grant {
	out := map[string]Grant{}
	entries, _ := catalog(root)
	for _, e := range entries {
		if e.approved(kind) {
			if _, ok := e.verify(root, kind); ok {
				out[strings.TrimPrefix(e.File, kind+"/")] = e.Grant
			}
		}
	}
	return out
}

// covers reports whether a track may be used on every given platform.
func (e entry) covers(platforms []string) bool {
	return len(e.Platforms) == 0 || !slices.ContainsFunc(platforms, func(p string) bool { return !slices.Contains(e.Platforms, p) })
}
