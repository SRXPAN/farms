package cloudart

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"farms/internal/artpack"
)

// LayerDir holds what the local check has cut out of the drawings.
func LayerDir(root, order string) string { return filepath.Join(Dir(root, order), "layers") }

// Ready tells what the set still lacks. Empty when it may go to the library.
func Ready(calls []Call) string {
	var lack []string
	for _, p := range parts {
		if p.Must && !slices.ContainsFunc(Latest(calls), func(c Call) bool { return c.Part == p.Name && c.Fit == "ok" }) {
			lack = append(lack, strings.ToLower(p.Label))
		}
	}
	if len(lack) > 0 {
		return "Бракує обов’язкових малюнків: " + strings.Join(lack, ", ")
	}
	return ""
}

// Assemble builds a pack from the layers, with the origin of every drawing. The pack still waits for the rights.
func Assemble(root string, o Order, calls []Call, revision int, now time.Time) (artpack.Pack, map[string][]byte, error) {
	if why := Ready(calls); why != "" {
		return artpack.Pack{}, nil, errors.New(why)
	}
	type used struct {
		Part, Prompt, SHA string
		Seed              int64
	}
	var made []used
	references := append([]string{o.Base}, o.Refs...)
	p := artpack.Pack{Format: 1, ID: o.Character, Name: o.Name, Revision: revision, Width: artpack.Width, Height: artpack.Height, Neck: []int{o.NeckX, o.NeckY}}
	data := map[string][]byte{}
	add := func(f artpack.File) error {
		raw, err := os.ReadFile(filepath.Join(LayerDir(root, o.ID), f.Name))
		if err != nil {
			return errors.New("немає шару " + f.Name + ". Складіть набір ще раз")
		}
		f.Width, f.Height, f.Size, f.SHA = artpack.Width, artpack.Height, len(raw), artpack.Hash(raw)
		if !f.ValidImage(raw) {
			return errors.New("шар " + f.Name + " порожній або пошкоджений. Перемалюйте його")
		}
		p.Files, data[f.Name] = append(p.Files, f), raw
		return nil
	}
	for _, name := range []string{"head", "body_idle", "eyes_open", "mouth_X"} {
		if err := add(artpack.File{Name: name + ".png", Role: "base"}); err != nil {
			return p, nil, err
		}
	}
	var seed int64
	for _, c := range calls {
		if c.SHA == o.Base && c.Part == TrialPart {
			seed = c.Seed
			made = append(made, used{c.Part, c.Prompt, c.SHA, c.Seed})
		}
	}
	for _, c := range Latest(calls) {
		if c.Fit != "ok" {
			continue
		}
		f := artpack.File{Name: c.Part + ".png", Role: "base"}
		if part, _ := o.PartOf(c.Part); part.Kind == "outfit" {
			f.Role, f.Poses, f.Tags = "outfit", c.Poses, []string{part.Label}
		}
		if err := add(f); err != nil {
			return p, nil, err
		}
		made = append(made, used{c.Part, c.Prompt, c.SHA, c.Seed})
		if len(references) < 32 {
			references = append(references, c.SHA)
		}
	}
	params, _ := json.Marshal(made)
	p.Origin = artpack.Origin{Author: "Власник бренду", Date: now.Format(time.DateOnly), Method: "generated", Terms: "Модель під Apache 2.0, сервіс fal.ai за його умовами",
		Proof: "Замовлення " + o.ID, References: references, Model: Model, Revision: "fal.ai, " + now.Format(time.DateOnly), License: Licence,
		Notebook: "Frankenstein cloudart v1", Params: artpack.Hash(params), Seed: &seed}
	return p, data, p.Validate()
}
