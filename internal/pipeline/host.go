package pipeline

import (
	"context"
	"farms/internal/artpack"
	"fmt"
	"strings"

	"farms/internal/db"
	"farms/internal/mascots"
)

// hostOf returns the brand's host settings and its character. A read error keeps the defaults and is
// logged: a broken row must not stop production.
func (e *Engine) hostOf(ctx context.Context, brandID string) (db.HostStyle, mascots.Choice, bool) {
	style, order := db.DefaultHostStyle(), 0
	if e.Store != nil {
		var err error
		if style, order, err = e.Store.GetHostStyle(ctx, brandID); err != nil {
			e.warn(nil, "налаштування маскота не прочитано, використано типові", "brand_id", brandID, "err", err)
		}
	}
	if e.Store != nil && strings.HasPrefix(style.Mascot, "art_") && len(style.Mascot) == 28 {
		a, err := e.Store.ArtHost(ctx, brandID, style.Mascot)
		if err != nil || a.Allowed() != nil {
			return style, mascots.Choice{}, false
		}
		return style, libraryChoice(e.Root, a, style.MascotHue), true
	}
	who, ok := mascots.Resolve(e.Root, style.Mascot, style.MascotHue, order)
	return style, who, ok
}

func libraryChoice(root string, a artpack.Edition, hue int) mascots.Choice {
	return mascots.Choice{ID: a.Choice(), Name: a.Pack.Name, Path: artpack.Dir(root, a.Key), Hue: hue, Motion: mascots.Basic, Edition: &a}
}

// hostExtras adds the host, the pace and the caption accents to a render request.
func hostExtras(extras map[string]any, style db.HostStyle, who mascots.Choice, ok bool, sb topicStoryboard, spans []span) {
	extras["pace_sec"] = style.PaceSec
	sub, _ := extras["sub_style"].(map[string]any)
	if sub != nil {
		sub["key_color"] = style.SubKeyColor
	}
	var words []string
	scenes := make([]map[string]any, 0, len(spans))
	for i, sp := range spans {
		if i < len(sb.Scenes) {
			words = append(words, sb.Scenes[i].Keywords...)
			scenes = append(scenes, map[string]any{"start_ms": sp.StartMs, "end_ms": sp.EndMs, "mood": sb.Scenes[i].Mood, "text": sb.Scenes[i].Narration})
		}
	}
	extras["keywords"] = words
	if !ok {
		return
	}
	mascot := map[string]any{"path": who.Path, "hue": who.Hue, "size_pct": style.SizePct, "side": style.Side, "scenes": scenes, "hook_ms": hostGreetingMs}
	if sub != nil {
		mascot["sub_pos_pct"], mascot["sub_size"] = sub["pos_pct"], sub["size"]
	}
	extras["mascot"] = mascot
}

// hostGreetingMs is how long the character stays large at the start, a little under the hook text.
const hostGreetingMs = 3000

// hostPersona tells the writer who speaks, so the words fit the character on the screen.
func hostPersona(persona string, who mascots.Choice, ok bool) string {
	if !ok || who.Host == "" {
		return orDash(persona)
	}
	return fmt.Sprintf("%s\nThe viewer sees the narrator on screen: %s. Write the lines as this character talking to one viewer. "+
		"Never present the character as a human expert.", orDash(persona), who.Host)
}
