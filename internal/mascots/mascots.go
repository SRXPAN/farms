// Package mascots finds the on-screen host of a brand: a drawn character from config/mascots or an
// image the owner put into data/assets/mascots.
package mascots

import (
	"bytes"
	"encoding/json"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"farms/internal/audioassets"
)

const (
	Auto       = "auto"
	filePrefix = "file:"
	hueStep    = 47 // colour distance between brands that share a character
)

// Mascot is one built-in character. Host describes its personality to the script writer.
type Mascot struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Host string `json:"host"`
}

// Choice is the character of one brand, ready for the renderer.
type Choice struct {
	ID, Name, Host, Path string
	Hue                  int
}

// File is the name of the owner's image, "" for a built-in character.
func (c Choice) File() string {
	name, _ := strings.CutPrefix(c.ID, filePrefix)
	if name == c.ID {
		return ""
	}
	return name
}

// HasAlpha reports whether a PNG or WebP can have a transparent background. head: the first bytes.
func HasAlpha(head []byte) bool {
	if cfg, err := png.DecodeConfig(bytes.NewReader(head)); err == nil {
		if p, ok := cfg.ColorModel.(color.Palette); ok {
			return slices.ContainsFunc(p, func(c color.Color) bool { _, _, _, a := c.RGBA(); return a < 0xffff })
		}
		return cfg.ColorModel == color.NRGBAModel || cfg.ColorModel == color.NRGBA64Model
	}
	if len(head) < 25 || string(head[:4]) != "RIFF" || string(head[8:12]) != "WEBP" {
		return false
	}
	switch string(head[12:16]) {
	case "VP8X":
		return head[20]&0x10 != 0
	case "VP8L":
		return head[24]&0x10 != 0
	}
	return false
}

var (
	idRe   = regexp.MustCompile(`^[a-z0-9_-]{1,32}$`)
	fileRe = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,100}\.(png|webp)$`)
)

// Valid reports whether value can be stored as a brand's choice.
func Valid(value string) bool {
	if name, ok := strings.CutPrefix(value, filePrefix); ok {
		return fileRe.MatchString(name)
	}
	return value == "" || idRe.MatchString(value)
}

func dir(root string) string { return filepath.Join(root, "config", "mascots") }

// List returns the built-in characters sorted by ID.
func List(root string) []Mascot {
	entries, _ := os.ReadDir(dir(root))
	out := []Mascot{}
	for _, e := range entries {
		var m Mascot
		raw, err := os.ReadFile(filepath.Join(dir(root), e.Name(), "mascot.json"))
		if err == nil && json.Unmarshal(raw, &m) == nil && m.ID == e.Name() && idRe.MatchString(m.ID) {
			out = append(out, m)
		}
	}
	return out
}

// Preview is the picture of a built-in character, or "" for an unknown ID.
func Preview(root, id string) string {
	if !idRe.MatchString(id) {
		return ""
	}
	return filepath.Join(dir(root), id, "preview.png")
}

// Resolve turns the stored setting into a character. In auto mode the order of the brand decides, so
// brands get different characters first and different colours of them after that. ok=false: no host.
func Resolve(root, setting string, hue, order int) (c Choice, ok bool) {
	if name, custom := strings.CutPrefix(setting, filePrefix); custom {
		path := filepath.Join(root, "data", "assets", "mascots", name)
		st, err := os.Lstat(path)
		if !fileRe.MatchString(name) || err != nil || !st.Mode().IsRegular() || audioassets.Disabled(root)["mascots/"+name] {
			return c, false
		}
		return Choice{ID: setting, Path: path, Hue: hue}, true
	}
	all := List(root)
	if setting == "" || len(all) == 0 {
		return c, false
	}
	i := slices.IndexFunc(all, func(m Mascot) bool { return m.ID == setting })
	if setting == Auto {
		order = max(0, order)
		i = order % len(all)
		hue += order / len(all) * hueStep
	}
	if i < 0 {
		return c, false
	}
	m := all[i]
	return Choice{ID: m.ID, Name: m.Name, Host: m.Host, Path: filepath.Join(dir(root), m.ID), Hue: hue % 360}, true
}
