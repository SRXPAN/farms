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

	"farms/internal/artpack"
	"farms/internal/audioassets"
)

const (
	Auto       = "auto"
	filePrefix = "file:"
	hueStep    = 47 // colour distance between brands that share a character
)

// How much a character can move.
const (
	Full  = "full"  // every pose, look and thing of the plan
	Basic = "basic" // layers of an older or a smaller pack: missing poses become simpler ones
	Flat  = "flat"  // one picture: it hops and tilts with the voice, the mouth does not move
)

// Mascot is one layered character. Host describes its personality to the script writer.
type Mascot struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Host   string `json:"host"`
	Motion string `json:"-"`
	dir    string
}

// Choice is the character of one brand, ready for the renderer.
type Choice struct {
	Edition              *artpack.Edition
	ID, Name, Host, Path string
	Motion               string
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

// Layers a pack cannot do without, and the ones that make the full set. The renderer checks the same list.
var (
	needed = []string{"head", "body_idle", "eyes_open", "mouth_X", "mouth_D"}
	full   = []string{"body_think", "body_shrug", "body_hold", "eyes_up", "eyes_squint", "eyes_sad", "eyes_angry", "mouth_flat", "mouth_sad", "prop_card", "prop_lens"}
)

func has(dir string, layers []string) bool {
	return !slices.ContainsFunc(layers, func(name string) bool {
		st, err := os.Stat(filepath.Join(dir, name+".png"))
		return err != nil || !st.Mode().IsRegular()
	})
}

func packs(dir string) []Mascot {
	entries, _ := os.ReadDir(dir)
	out := []Mascot{}
	for _, e := range entries {
		m := Mascot{Motion: Basic, dir: filepath.Join(dir, e.Name())}
		raw, err := os.ReadFile(filepath.Join(m.dir, "mascot.json"))
		if err != nil || json.Unmarshal(raw, &m) != nil || m.ID != e.Name() || !idRe.MatchString(m.ID) || m.ID == Auto || !has(m.dir, needed) {
			continue
		}
		if has(m.dir, full) {
			m.Motion = Full
		}
		out = append(out, m)
	}
	return out
}

func builtIn(root string) []Mascot { return packs(filepath.Join(root, "config", "mascots")) }

// List returns the built-in characters and then the layer sets of the owner from data/assets/mascots. A
// built-in one is never replaced by an own set with the same name.
func List(root string) []Mascot {
	out := builtIn(root)
	for _, m := range packs(filepath.Join(root, "data", "assets", "mascots")) {
		if !slices.ContainsFunc(out, func(b Mascot) bool { return b.ID == m.ID }) {
			out = append(out, m)
		}
	}
	return out
}

// Preview is the picture of a layered character, or "" for an unknown ID.
func Preview(root, id string) string {
	all := List(root)
	i := slices.IndexFunc(all, func(m Mascot) bool { return m.ID == id })
	if i < 0 {
		return ""
	}
	if path := filepath.Join(all[i].dir, "preview.png"); has(all[i].dir, []string{"preview"}) {
		return path
	}
	return filepath.Join(all[i].dir, "head.png")
}

// Partner is the second character of a talk: another one, or the same in another colour when the story wants two of
// a kind. An own picture has no other colours, so its guest is always another character.
func Partner(root string, c Choice, twin bool) (Choice, bool) {
	all := builtIn(root)
	if len(all) == 0 {
		return Choice{}, false
	}
	i := slices.IndexFunc(all, func(m Mascot) bool { return m.ID == c.ID })
	if !twin || i < 0 {
		i = (i + 1) % len(all)
	}
	m := all[i]
	out := Choice{ID: m.ID, Name: m.Name, Host: m.Host, Path: m.dir, Motion: m.Motion}
	if m.ID == c.ID {
		out.Hue = (c.Hue + 150) % 360
	}
	return out, true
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
		return Choice{ID: setting, Path: path, Motion: Flat, Hue: hue}, true
	}
	all := List(root)
	if setting == "" || len(all) == 0 {
		return c, false
	}
	i := slices.IndexFunc(all, func(m Mascot) bool { return m.ID == setting })
	if own := builtIn(root); setting == Auto && len(own) > 0 {
		order = max(0, order)
		i = order % len(own)
		hue += order / len(own) * hueStep
	}
	if i < 0 {
		return c, false
	}
	m := all[i]
	return Choice{ID: m.ID, Name: m.Name, Host: m.Host, Path: m.dir, Motion: m.Motion, Hue: hue % 360}, true
}
