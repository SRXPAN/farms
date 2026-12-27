package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"farms/internal/artpack"
	"farms/internal/db"
	"farms/internal/mascots"
	"farms/internal/verdict"
)

// Verify early, before synthesizing. A pinned version survives activation of a newer edition.
func (e *Engine) artPlan(ctx context.Context, v db.Variant, sb topicStoryboard) (db.HostStyle, mascots.Choice, bool, error) {
	h, who, on := e.hostOf(ctx, v.BrandID)
	if !sb.planned() {
		if who.Edition != nil {
			return h, who, false, fmt.Errorf("для набору потрібен посценний план")
		}
		return h, who, on, nil
	}
	pin, err := e.Store.PinnedArt(ctx, v.BrandID, v.ID)
	if err != nil {
		return h, who, false, err
	}
	if pin != "" {
		a, err := e.Store.ArtEdition(ctx, v.BrandID, pin)
		if err != nil {
			return h, who, false, db.ErrArtChanged
		}
		who, on = libraryChoice(e.Root, a, h.MascotHue), true
	}
	places, err := e.Store.BrandPlatforms(ctx, v.BrandID)
	if err != nil {
		return h, who, false, err
	}
	for i, sc := range sb.Scenes {
		if !sc.Show.HasHost() {
			continue
		}
		if who.Edition == nil {
			if !on && strings.HasPrefix(h.Mascot, "art_") {
				return h, who, false, fmt.Errorf("сцена %d: набір відкликано, замініть ведучого", i+1)
			}
			continue
		}
		a := who.Edition
		if err = a.Allowed(places...); err != nil {
			return h, who, false, fmt.Errorf("сцена %d: %w. Оберіть іншого ведучого й збережіть вигляд сцени", i+1, err)
		}
		err = a.Pack.Verify(e.Root)
		if err == nil {
			err = e.Store.PinArt(ctx, v.BrandID, v.ID, *a)
		}
		if err != nil {
			return h, who, false, fmt.Errorf("сцена %d: %w", i+1, err)
		}
		break
	}
	return h, who, on, nil
}

func (e *Engine) artCredits(ctx context.Context, v db.Variant, sb topicStoryboard, m *renderManifest, who mascots.Choice, data map[string]any) error {
	var report []stageAnswer
	b, _ := json.Marshal(data["stage"])
	if who.Edition != nil && json.Unmarshal(b, &report) != nil {
		return artpack.ErrPack
	}
	pics, err := e.Store.Pictures(ctx, v.BrandID, sb.TopicID)
	if err != nil {
		return err
	}
	places, err := e.Store.BrandPlatforms(ctx, v.BrandID)
	if err != nil {
		return err
	}
	for i := range m.Stage {
		cut := &m.Stage[i]
		if cut.Host && who.Edition != nil {
			a, err := e.Store.ArtEdition(ctx, v.BrandID, who.Edition.Key)
			if err != nil || a.Allowed(places...) != nil {
				return db.ErrArtChanged
			}
			credit := a.Credit()
			for _, r := range report {
				if r.Scene != cut.Scene {
					continue
				}
				credit.Fallback = r.Fallback
				for _, name := range r.Layers {
					f, ok := a.Pack.Lookup(name)
					if !ok {
						return artpack.ErrPack
					}
					credit.Layers = append(credit.Layers, f)
				}
			}
			if len(credit.Layers) == 0 {
				return artpack.ErrPack
			}
			cut.Art = append(cut.Art, credit)
		}
		for _, part := range m.Cuts {
			pic, ok := pics[part.Shot]
			if !ok || part.Scene != cut.Scene {
				continue
			}
			a, err := e.Store.ArtEdition(ctx, v.BrandID, pic.Key)
			if err != nil || a.Allowed(places...) != nil || len(pic.Scenes) > 0 && !slices.Contains(pic.Scenes, cut.Scene) {
				return db.ErrArtChanged
			}
			f, ok := a.Pack.Lookup(pic.Name)
			if !ok {
				return artpack.ErrPack
			}
			credit := a.Credit()
			credit.Layers = []artpack.File{f}
			cut.Art = append(cut.Art, credit)
		}
	}
	return nil
}

// wornRefusal says why the edition a finished video was drawn with may not be published today.
func (e *Engine) wornRefusal(ctx context.Context, v db.Variant) (refused, err error) {
	pin, err := e.Store.PinnedArt(ctx, v.BrandID, v.ID)
	if err != nil || pin == "" {
		return nil, err
	}
	places, err := e.Store.BrandPlatforms(ctx, v.BrandID)
	if err != nil {
		return nil, err
	}
	a, err := e.Store.ArtEdition(ctx, v.BrandID, pin)
	if err != nil {
		return db.ErrArtChanged, nil
	}
	return a.Allowed(places...), nil
}

func (in *finalInput) wornFindings() []verdict.Finding {
	for _, cut := range in.m.Stage {
		if in.host != nil && cut.Host && len(cut.Art) > 0 {
			return []verdict.Finding{finding(verdict.Block, verdict.Shots, "host_rights", cut.Scene, cut.Start,
				"Ведучого не можна публікувати: "+in.host.Error(), "Обери іншого ведучого й збережи вигляд сцени")}
		}
	}
	return nil
}

// host is the character of one video: the edition it was started with, or the choice of the brand.
func (c *casting) host(ctx context.Context, variant string) (db.HostStyle, mascots.Choice, bool, error) {
	style, who, on := c.e.hostOf(ctx, c.brand)
	pin, err := c.e.Store.PinnedArt(ctx, c.brand, variant)
	if err != nil || pin == "" {
		return style, who, on, err
	}
	a, err := c.e.Store.ArtEdition(ctx, c.brand, pin)
	if err != nil {
		return style, who, false, db.ErrArtChanged
	}
	if a.Allowed(c.platforms...) != nil {
		return style, who, on, nil // a saved scene moves the video to the present choice of the brand
	}
	return style, libraryChoice(c.e.Root, a, style.MascotHue), true, nil
}

// wear gives the frame of one scene the clothes and the gesture it has inside the whole video.
func (e *Engine) wear(out map[string]any, style db.HostStyle, who mascots.Choice, sb topicStoryboard, i int) {
	one, ok := out["mascot"].(map[string]any)
	if who.Edition == nil || !ok {
		return
	}
	var spans []span
	at := int64(0)
	for _, sc := range sb.Scenes {
		end := at + int64(sc.Sec*1000)
		spans, at = append(spans, span{StartMs: at, EndMs: end}), end
	}
	whole := map[string]any{}
	hostExtras(whole, style, who, true, sb, spans)
	e.stageExtras(whole, who, true, sb)
	all, ok := whole["mascot"].(map[string]any)
	if !ok {
		return
	}
	from, to := all["scenes"].([]map[string]any), one["scenes"].([]map[string]any)
	if i < len(from) && len(to) == 1 {
		for _, k := range []string{"art", "pose", "eyes", "rest"} {
			to[0][k] = from[i][k]
		}
	}
}
