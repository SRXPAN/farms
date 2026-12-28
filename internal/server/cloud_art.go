package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"

	"farms/internal/cloudart"
	"farms/internal/config"
	"farms/internal/models"
)

const falKey = "FAL_API_KEY"

// falAddress puts a simulator of this computer in place of the provider. Another computer is never allowed.
func falAddress(cfg config.Config) func(string) string {
	base, err := cfg.FalAPI()
	if err != nil || base == "" {
		return nil
	}
	return func(real string) string {
		u, err := url.Parse(real)
		if err != nil {
			return base
		}
		return base + "/" + u.Host + u.RequestURI()
	}
}

// falNow is read before every request, so a replaced or removed key works at once.
func (s *Server) falNow() (string, func(string) string) {
	cfg, err := s.loadConfig()
	if err != nil {
		return "", nil
	}
	if _, err = cfg.FalAPI(); err != nil {
		return "", nil // a wrong address stops the work instead of sending it to the real provider
	}
	return cfg.Value(falKey), falAddress(cfg)
}

func (s *Server) cloudEngine() *cloudart.Engine {
	return cloudart.New(s.opts.Store, cloudart.NewFal(s.falNow), s.cutArt, s.opts.Root, s.feed.add)
}

// cutArt runs the local check of the drawings. Nothing leaves the computer here.
func (s *Server) cutArt(ctx context.Context, o cloudart.Order, base string, calls []cloudart.Call) (neck [2]int, fits map[string]cloudart.Fit, err error) {
	dir := cloudart.Dir(s.opts.Root, o.ID)
	if _, err = cloudart.Open(dir, base); err != nil {
		return neck, nil, err
	}
	work, err := os.MkdirTemp(dir, "cut_")
	if err != nil {
		return neck, nil, errors.New("не вдалося створити теку, перевірте місце на диску")
	}
	defer os.RemoveAll(work)
	parts := []map[string]string{}
	for _, c := range calls {
		part, ok := o.PartOf(c.Part)
		if !ok || c.Fit == "drop" {
			continue
		}
		if _, err = cloudart.Open(dir, c.SHA); err != nil {
			return neck, nil, err
		}
		parts = append(parts, map[string]string{"name": c.Part, "kind": part.Kind, "path": filepath.Join(dir, c.SHA+".png")})
	}
	payload := map[string]any{"mode": "art_set", "folder": dir, "base": filepath.Join(dir, base+".png"), "parts": parts}
	if o.Neck > 0 {
		payload["neck"] = o.Neck
	}
	out, err := s.runLocal(ctx, models.StageRenderer, []string{"renderer", "ffmpeg_stable_ts"}, o.ID, work, payload)
	if out.CoreErr == models.CoreErrInvalidMedia && out.ErrorReason != "" {
		return neck, nil, errors.New(out.ErrorReason) // the drawing itself, in the words of the check
	}
	if err != nil || out.Result == nil {
		return neck, nil, errors.New("перевірка шарів не запустилася. Перевірте компоненти й натисніть «Скласти ще раз»")
	}
	if !out.Result.OK {
		if out.ErrorReason != "" {
			return neck, nil, errors.New(out.ErrorReason)
		}
		return neck, nil, errors.New("шари не складено")
	}
	var got struct {
		Neck  [2]int                  `json:"neck"`
		Parts map[string]cloudart.Fit `json:"parts"`
	}
	raw, _ := json.Marshal(out.Result.Data)
	if err = json.Unmarshal(raw, &got); err != nil {
		return neck, nil, errors.New("перевірка шарів відповіла незрозуміло")
	}
	layers := cloudart.LayerDir(s.opts.Root, o.ID)
	if err = errors.Join(os.RemoveAll(layers), os.Rename(work, layers)); err != nil {
		return neck, nil, errors.New("не вдалося зберегти шари, закрийте програми, що їх відкрили")
	}
	return got.Neck, got.Parts, nil
}
