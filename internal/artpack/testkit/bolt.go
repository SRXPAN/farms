// Package testkit assembles an offline fixture from Factory's own Bolt layers.
package testkit

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"farms/internal/artpack"
)

func Bolt(t *testing.T, root string) (artpack.Pack, map[string][]byte) {
	t.Helper()
	p := artpack.Pack{Format: 1, Name: "Bolt QA", ID: "test_bolt", Revision: 1, Width: 640, Height: 760, Neck: []int{320, 494},
		Origin: artpack.Origin{Author: "Factory", Method: "drawn", Date: "2026-12-27", Terms: "Local QA only", Proof: "Fixture 07"}}
	data := map[string][]byte{}
	add := func(name, role, source string, tags, poses []string) {
		var b bytes.Buffer
		if source == "" {
			img := image.NewRGBA(image.Rect(0, 0, 640, 760))
			ink, spot := color.RGBA{20, 55, 120, 255}, image.Rect(296, 525, 344, 545)
			if name == "stripe.png" {
				ink, spot = color.RGBA{180, 75, 30, 255}, image.Rect(270, 540, 370, 556)
			}
			draw.Draw(img, spot, image.NewUniform(ink), image.Point{}, draw.Src)
			if err := png.Encode(&b, img); err != nil {
				t.Fatal(err)
			}
		} else {
			raw, err := os.ReadFile(filepath.Join(root, "config", "mascots", "bolt", source+".png"))
			if err != nil {
				t.Fatal(err)
			}
			b.Write(raw)
		}
		raw := b.Bytes()
		c, err := png.DecodeConfig(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		p.Files = append(p.Files, artpack.File{Name: name, Role: role, Tags: tags, Poses: poses, Width: c.Width, Height: c.Height, SHA: artpack.Hash(raw), Size: len(raw)})
		data[name] = raw
	}
	for _, n := range []string{"head", "eyes_open", "eyes_closed", "eyes_left", "eyes_right", "mouth_X", "mouth_D", "body_idle", "body_hold"} {
		add(n+".png", "base", n, nil, nil)
	}
	add("ask.png", "expression", "eyes_up", []string{"curious"}, nil)
	add("smile.png", "expression", "eyes_happy", []string{"delight"}, nil)
	add("point.png", "pose", "body_point", nil, []string{"point"})
	add("offer.png", "pose", "body_shrug", nil, []string{"shrug"})
	for _, n := range []string{"tie.png", "stripe.png"} {
		add(n, "outfit", "", nil, []string{"idle", "wave", "point", "think", "hold", "shrug", "cheer"})
	}
	add("glass.png", "prop", "prop_lens", []string{"lens"}, nil)
	add("example.png", "illustration", "preview", []string{"robot"}, nil)
	return p, data
}

func Archive(t *testing.T, p artpack.Pack, data map[string][]byte, extra string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	put := func(name string, raw []byte) {
		h := &zip.FileHeader{Name: name}
		if name == "link.png" {
			h.SetMode(os.ModeSymlink | 0777)
		}
		w, err := z.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write(raw); err != nil {
			t.Fatal(err)
		}
	}
	doc, _ := json.Marshal(p)
	put("pack.json", doc)
	for n, d := range data {
		put(n, d)
	}
	if extra != "" {
		put(extra, nil)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// Recolour keeps the drawing and changes its colour only.
func Recolour(t *testing.T, raw []byte) []byte {
	t.Helper()
	src, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	out := image.NewNRGBA(src.Bounds())
	for y := out.Rect.Min.Y; y < out.Rect.Max.Y; y++ {
		for x := out.Rect.Min.X; x < out.Rect.Max.X; x++ {
			if _, _, _, a := src.At(x, y).RGBA(); a > 0 {
				out.Set(x, y, color.NRGBA{200, 20, 20, 255})
			}
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, out); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
