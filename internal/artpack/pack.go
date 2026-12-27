// Package artpack validates offline character libraries before any file becomes visible to a brand.
package artpack

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Limits of a pack. They hold before anything is unpacked.
const (
	MaxBytes      = 64 << 20
	MaxFile       = 12 << 20
	MaxFiles      = 192
	Width, Height = 640, 760
)

type Origin struct {
	Author     string   `json:"author"`
	Date       string   `json:"date"`
	Method     string   `json:"method"`
	Terms      string   `json:"terms"`
	Proof      string   `json:"proof"`
	References []string `json:"references,omitempty"`
	Model      string   `json:"model,omitempty"`
	Revision   string   `json:"revision,omitempty"`
	License    string   `json:"license,omitempty"`
	Notebook   string   `json:"notebook,omitempty"`
	Params     string   `json:"params_sha256,omitempty"`
	Seed       *int64   `json:"seed,omitempty"`
}
type File struct {
	Name   string   `json:"name"`
	Role   string   `json:"role"`
	Tags   []string `json:"tags,omitempty"`
	Poses  []string `json:"poses,omitempty"`
	Width  int      `json:"width"`
	Height int      `json:"height"`
	Size   int      `json:"size"`
	SHA    string   `json:"sha256"`
}
type Pack struct {
	Format   int    `json:"format"`
	ID       string `json:"id"`
	Name     string `json:"name"`
	Revision int    `json:"revision"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	Neck     []int  `json:"neck"`
	Origin   Origin `json:"origin"`
	Files    []File `json:"files"`
}

var (
	identifier = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,26}$`)
	digest     = regexp.MustCompile(`^[a-f0-9]{64}$`)
	filename   = regexp.MustCompile(`^[a-z][a-zA-Z0-9_-]{0,60}\.png$`)
	reserved   = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[0-9]|lpt[0-9])$`)
	public     = regexp.MustCompile(`^[\pL\pN ._(),+'’/-]{1,140}$`)
	secret     = regexp.MustCompile(`(?i)token|secret|passwd|password|bearer|cookie|api.key|sk-|https?[:/]|\.\.|^/|^[a-z]/|[a-z0-9_-]{45}`)
	base       = regexp.MustCompile(`^(head|body_(idle|wave|point|cheer|think|shrug|hold)|eyes_(open|closed|happy|wide|left|right|up|squint|sad|angry)|mouth_([XABCDEF]|sad|flat)|prop_(card|lens))\.png$`)
	poses      = strings.Fields("idle wave point cheer think shrug hold")
	emotions   = strings.Fields("neutral curious shock humor thinking serious anger suspicion delight sadness")
	mandatory  = []string{"head.png", "body_idle.png", "eyes_open.png", "eyes_closed.png", "mouth_X.png", "mouth_D.png"}
	ErrPack    = errors.New("набір не прийнято")
)

// refuse names what is wrong. The text goes to the owner as it is, so it never repeats a value of the pack.
func refuse(why string) error { return fmt.Errorf("%w: %s", ErrPack, why) }

func Description(v string) bool {
	return public.MatchString(v) && !secret.MatchString(v) && strings.TrimSpace(v) != ""
}
func Hash(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }
func (p Pack) Key() string    { raw, _ := json.Marshal(p); return Hash(raw) }
func (p Pack) Lookup(name string) (File, bool) {
	for _, f := range p.Files {
		if f.Name == name {
			return f, true
		}
	}
	return File{}, false
}

func (p Pack) Validate() error {
	switch {
	case p.Format != 1:
		return refuse("версія формату не підтримується")
	case !identifier.MatchString(p.ID) || secret.MatchString(p.ID) || reserved.MatchString(p.ID) || !Description(p.Name) || p.Revision < 1:
		return refuse("перевірте назву, ID і ревізію")
	case p.Width != Width || p.Height != Height || len(p.Neck) != 2 || p.Neck[0] <= 0 || p.Neck[0] >= Width || p.Neck[1] <= 0 || p.Neck[1] >= Height:
		return refuse("полотно має бути 640 × 760 з точкою шиї всередині")
	case len(p.Files) == 0 || len(p.Files) > MaxFiles:
		return refuse("у наборі має бути від 6 до 192 файлів")
	}
	o := p.Origin
	if _, err := time.Parse(time.DateOnly, o.Date); err != nil || !Description(o.Author) || !Description(o.Terms) || !Description(o.Proof) || len(o.References) > 32 {
		return refuse("у походженні потрібні автор, дата, умови й підстава без адрес і ключів")
	}
	if slices.ContainsFunc(o.References, func(v string) bool { return !digest.MatchString(v) }) {
		return refuse("референси записують лише відбитками SHA-256")
	}
	if o.Method == "generated" {
		if !Description(o.Model) || !Description(o.Revision) || !Description(o.License) || !Description(o.Notebook) || !digest.MatchString(o.Params) || len(o.References) == 0 {
			return refuse("для генерації потрібні модель, ревізія, ліцензія, ноутбук, параметри й референси")
		}
	} else if o.Method != "drawn" || o.Model+o.Revision+o.License+o.Notebook+o.Params != "" || o.Seed != nil {
		return refuse("метод створення не збігається з описом походження")
	}
	names, hashes := map[string]bool{}, map[string]bool{}
	for _, f := range p.Files {
		n := strings.ToLower(f.Name)
		if !filename.MatchString(f.Name) || secret.MatchString(f.Name) || reserved.MatchString(strings.TrimSuffix(n, ".png")) {
			return refuse("неприпустима назва файлу в маніфесті")
		}
		if names[n] || hashes[f.SHA] {
			return refuse("файл " + f.Name + " повторюється")
		}
		if !digest.MatchString(f.SHA) || len(f.Tags) > 16 || len(f.Poses) > 7 {
			return refuse("перевірте відбиток, теги й пози файлу " + f.Name)
		}
		names[n], hashes[f.SHA] = true, true
		if f.Role != "illustration" && (f.Width != Width || f.Height != Height) {
			return refuse("шар " + f.Name + " має інший розмір полотна")
		}
		if slices.ContainsFunc(f.Tags, func(v string) bool { return !Description(v) || len(v) > 60 }) {
			return refuse("неприпустимий тег у " + f.Name)
		}
		if slices.ContainsFunc(f.Poses, func(v string) bool { return !slices.Contains(poses, v) }) {
			return refuse("невідома поза в " + f.Name)
		}
		if base.MatchString(f.Name) != (f.Role == "base") {
			return refuse("роль не відповідає назві " + f.Name)
		}
		if why := f.lacks(); why != "" {
			return refuse(f.Name + ": " + why)
		}
	}
	for _, n := range mandatory {
		if _, ok := p.Lookup(n); !ok {
			return refuse("бракує шару " + n)
		}
	}
	return nil
}

// lacks tells what the role of a file still needs.
func (f File) lacks() string {
	first := ""
	if len(f.Tags) > 0 {
		first = f.Tags[0]
	}
	switch f.Role {
	case "base":
	case "pose":
		if len(f.Poses) != 1 {
			return "жест має рівно одну позу"
		}
	case "expression":
		if !slices.Contains(emotions, first) {
			return "перший тег виразу має бути емоцією"
		}
	case "outfit":
		if !slices.Contains(f.Poses, "idle") {
			return "одяг має підходити до спокійної пози"
		}
	case "prop":
		if first != "card" && first != "lens" {
			return "перший тег предмета — card або lens"
		}
	case "illustration":
		if first == "" {
			return "ілюстрація потребує тегу"
		}
	default:
		return "невідома роль"
	}
	return ""
}

// Read checks the directory before decompression. No archive path is ever passed to an extractor.
func Read(raw []byte) (Pack, map[string][]byte, error) {
	var p Pack
	if len(raw) > MaxBytes {
		return p, nil, refuse("архів більший за 64 МБ")
	}
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil || len(z.File) > MaxFiles+1 {
		return p, nil, refuse("це не ZIP або файлів більше за 192")
	}
	seen := map[string]*zip.File{}
	var total uint64
	for _, f := range z.File {
		key := strings.ToLower(f.Name)
		if f.Name != "pack.json" && !filename.MatchString(f.Name) || !f.Mode().IsRegular() || f.Flags&1 != 0 {
			return p, nil, refuse("в архіві можуть бути лише pack.json і PNG без тек, посилань і паролів")
		}
		if seen[key] != nil {
			return p, nil, refuse("назви файлів в архіві збігаються")
		}
		if total += f.UncompressedSize64; f.UncompressedSize64 > MaxFile || total > 128<<20 {
			return p, nil, refuse("файл більший за 12 МБ або набір більший за 128 МБ")
		}
		seen[key] = f
	}
	meta := seen["pack.json"]
	if meta == nil || meta.UncompressedSize64 > 192<<10 {
		return p, nil, refuse("немає pack.json або він завеликий")
	}
	b, err := unpack(meta)
	if err != nil {
		return p, nil, refuse("pack.json пошкоджено")
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if d.Decode(&p) != nil || d.Decode(new(any)) != io.EOF {
		return p, nil, refuse("pack.json має зайві або неправильні поля")
	}
	if len(p.Files)+1 != len(seen) {
		return p, nil, refuse("перелік файлів не збігається з архівом")
	}
	if err = p.Validate(); err != nil {
		return p, nil, err
	}
	data := map[string][]byte{}
	for _, f := range p.Files {
		zf := seen[strings.ToLower(f.Name)]
		if zf == nil || zf.Name != f.Name || int(zf.UncompressedSize64) != f.Size {
			return p, nil, refuse("перелік файлів не збігається з архівом")
		}
		b, err := unpack(zf)
		if err != nil || !f.ValidImage(b) {
			return p, nil, refuse("зображення " + f.Name + " пошкоджене, має приховані дані або інший SHA-256")
		}
		data[f.Name] = b
	}
	return p, data, nil
}

func unpack(f *zip.File) ([]byte, error) {
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(io.LimitReader(r, int64(f.UncompressedSize64)+1))
}

func (f File) ValidImage(b []byte) bool {
	if len(b) != f.Size || Hash(b) != f.SHA {
		return false
	}
	// Allow only pixels and basic colour information, never EXIF/text or animation.
	for i := 8; i < len(b); {
		if len(b)-i < 12 {
			return false
		}
		n := int64(binary.BigEndian.Uint32(b[i:]))
		if n > int64(len(b)-i-12) {
			return false
		}
		switch string(b[i+4 : i+8]) {
		case "IHDR", "IDAT", "IEND", "PLTE", "tRNS", "gAMA", "cHRM", "sRGB", "pHYs":
		default:
			return false
		}
		i += 12 + int(n)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(b))
	if err != nil || cfg.Width != f.Width || cfg.Height != f.Height || cfg.Width > 4096 || cfg.Height > 4096 || cfg.Width*cfg.Height > 9000000 || b[24] != 8 {
		return false
	}
	r := bytes.NewReader(b)
	img, err := png.Decode(r)
	if err != nil || r.Len() != 0 {
		return false
	}
	if f.Role == "illustration" {
		return true
	}
	if b[25] != 6 {
		return false
	}
	mask := alpha(img)
	return bytes.IndexByte(mask, 0) >= 0 && bytes.IndexByte(mask, 1) >= 0
}

// alpha tells where a layer is drawn, one byte for a point.
func alpha(img image.Image) []byte {
	b := img.Bounds()
	mask := make([]byte, 0, b.Dx()*b.Dy())
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if _, _, _, a := img.At(x, y).RGBA(); a > 0 {
				mask = append(mask, 1)
			} else {
				mask = append(mask, 0)
			}
		}
	}
	return mask
}

func silhouette(raw []byte) string {
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return ""
	}
	return Hash(alpha(img))
}

func Dir(root, key string) string {
	return filepath.Join(root, "data", "assets", "mascots", "_library", key)
}
