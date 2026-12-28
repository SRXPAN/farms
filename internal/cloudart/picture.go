package cloudart

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	_ "image/jpeg" // a reference may be a photo of a drawing
	"image/png"
	"math"
	"os"
	"path/filepath"

	"farms/internal/artpack"
)

// Dir holds the pictures of one order. They never enter the public folder of mascots.
func Dir(root, order string) string { return filepath.Join(root, "data", "cloud_art", order) }

// Clean draws a reference again: at most one megapixel, on white, without EXIF, place, comments and name.
func Clean(raw []byte) ([]byte, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, errors.New("потрібне зображення PNG або JPG")
	}
	if min(cfg.Width, cfg.Height) < 200 || cfg.Width > 12000 || cfg.Height > 12000 || cfg.Width*cfg.Height > 60_000_000 {
		return nil, errors.New("зображення має бути від 200 точок і до 60 Мп")
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, errors.New("зображення пошкоджене")
	}
	b := img.Bounds()
	flat := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(flat, flat.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(flat, flat.Bounds(), img, b.Min, draw.Over)
	w, h := float64(b.Dx()), float64(b.Dy())
	k := min(1, 1024/max(w, h), math.Sqrt(1_000_000/(w*h)))
	var out bytes.Buffer
	if err := png.Encode(&out, shrink(flat, int(w*k), int(h*k))); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// shrink averages the points that fall into one, so thin lines stay.
func shrink(src *image.RGBA, w, h int) *image.RGBA {
	sw, sh := src.Rect.Dx(), src.Rect.Dy()
	if sw == w && sh == h {
		return src
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		top, bottom := y*sh/h, max(y*sh/h+1, (y+1)*sh/h)
		for x := range w {
			left, right := x*sw/w, max(x*sw/w+1, (x+1)*sw/w)
			var sum [3]int
			for sy := top; sy < bottom; sy++ {
				row := src.Pix[src.PixOffset(left, sy) : src.PixOffset(right-1, sy)+4]
				for i := 0; i < len(row); i += 4 {
					sum[0], sum[1], sum[2] = sum[0]+int(row[i]), sum[1]+int(row[i+1]), sum[2]+int(row[i+2])
				}
			}
			n := (bottom - top) * (right - left)
			out.SetRGBA(x, y, color.RGBA{uint8(sum[0] / n), uint8(sum[1] / n), uint8(sum[2] / n), 255})
		}
	}
	return out
}

// Received checks what came back before it is kept: a PNG of the ordered size and nothing else.
func Received(raw []byte) error {
	cfg, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width != Wide || cfg.Height != High {
		return errors.New("fal.ai повернув файл іншого виду або розміру")
	}
	if _, err = png.Decode(bytes.NewReader(raw)); err != nil {
		return errors.New("малюнок пошкоджено під час передавання")
	}
	return nil
}

// Keep writes a picture under its own SHA-256, whole or not at all.
func Keep(dir string, raw []byte) (string, error) {
	sha := artpack.Hash(raw)
	path := filepath.Join(dir, sha+".png")
	if old, err := os.ReadFile(path); err == nil && artpack.Hash(old) == sha {
		return sha, nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	part := path + ".part"
	f, err := os.Create(part)
	if err != nil {
		return "", err
	}
	_, err = f.Write(raw)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		_ = os.Remove(part)
		return "", err
	}
	return sha, os.Rename(part, path)
}

// Open reads a kept picture and checks that it is still the same.
func Open(dir, sha string) ([]byte, error) {
	raw, err := os.ReadFile(filepath.Join(dir, sha+".png"))
	if err != nil || artpack.Hash(raw) != sha {
		return nil, errors.New("малюнок замовлення зник або змінився")
	}
	return raw, nil
}
