package replication

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"farms/internal/db"
	"farms/internal/staging"
)

// scenePick is the part of a matched scene a clone has to carry: the shot, its spare shots and what the
// viewer is told about the picture. The rest is copied as it is.
type scenePick map[string]any

func (p scenePick) spare() (out []string) {
	list, _ := p["spare"].([]any)
	for _, v := range list {
		if id, ok := v.(string); ok {
			out = append(out, id)
		}
	}
	return out
}

func (p scenePick) with(shot string, spare []string) scenePick {
	out := scenePick{}
	for k, v := range p {
		out[k] = v
	}
	list := []any{}
	for _, id := range spare {
		if id != "" {
			list = append(list, id)
		}
	}
	out["shot"], out["spare"] = shot, list
	return out
}

// directed is a video whose scenes were matched one by one: it shows only footage with known rights.
func (s storyboard) directed() bool { return len(s.Scenes) > 0 && s.Scenes[0].Pick != nil }

// spares lists the additional shots of the scenes. The missing ones are simply not cloned.
func (s storyboard) spares() (out []string) {
	for _, sc := range s.Scenes {
		out = append(out, sc.Pick.spare()...)
	}
	return out
}

// moveShots replaces the shots of one brand with their copies in another one.
func (s *storyboard) moveShots(ids map[string]string) {
	for i, id := range s.ShotIDs {
		s.ShotIDs[i] = ids[id]
	}
	for i := range s.Scenes {
		if p := s.Scenes[i].Pick; p != nil {
			var spare []string
			for _, id := range p.spare() {
				spare = append(spare, ids[id])
			}
			s.Scenes[i].Pick = p.with(s.ShotIDs[i], spare)
		}
	}
}

// bare is what the translator sees: the words and the numbers of the shots.
func bare(scenes []storyScene) []storyScene {
	out := make([]storyScene, len(scenes))
	for i, sc := range scenes {
		out[i] = storyScene{Narration: sc.Narration, Shot: sc.Shot, Mood: sc.Mood}
	}
	return out
}

// keepPictures returns the pictures to the translated scenes.
func (s *storyboard) keepPictures(src storyboard, sameWords bool) {
	for i := range s.Scenes {
		if i < len(src.Scenes) {
			s.Scenes[i].Show = carried(src.Scenes[i].Show, sameWords)
			s.Scenes[i].Visual, s.Scenes[i].Need, s.Scenes[i].Pick = src.Scenes[i].Visual, src.Scenes[i].Need, src.Scenes[i].Pick
		}
	}
}

// carried takes the plan of a scene to another brand. The words inside a drawing are not translated, so in
// another language only a bare number stays and any other drawing is told by the host.
func carried(s *staging.Show, sameWords bool) *staging.Show {
	if s == nil {
		return nil
	}
	next := *s
	if s.Type == staging.Dialogue {
		next.Type, next.Turns, next.Guest = staging.Host, nil, ""
	}
	if s.Graphic == nil || sameWords {
		return &next
	}
	next.Graphic = nil
	if g := *s.Graphic; g.Kind == staging.Number {
		g.Title, g.Text, g.Unit = "", "", ""
		next.Graphic = &g
	} else if s.Type == staging.Scheme {
		next.Type = staging.Host
	}
	return &next
}

func sameLanguage(a, b string) bool {
	short := func(s string) string { return strings.ToLower(strings.SplitN(s, "-", 2)[0]) }
	return short(a) == short(b)
}

// split gives the second half of a scene its own shot from the spare ones of the same scene.
func (sc *storyScene) split() (storyScene, string, error) {
	spare := sc.Pick.spare()
	if len(spare) == 0 {
		return storyScene{}, "", errors.New("для довшого ролика бракує кадрів: одну сцену не можна показати двічі")
	}
	shot, _ := sc.Pick["shot"].(string)
	next := *sc
	next.Pick = sc.Pick.with(spare[0], spare[1:])
	sc.Pick = sc.Pick.with(shot, nil)
	return next, spare[0], nil
}

// allowed checks the shots against the permissions of the brand that receives them. A permission of one
// brand says nothing about another.
func (s *Service) allowed(ctx context.Context, brand string, directed bool, shots []db.TopicShot) error {
	grants, err := s.Store.FootageGrants(ctx, brand)
	if err != nil {
		return err
	}
	platforms, err := s.Store.BrandPlatforms(ctx, brand)
	if err != nil {
		return err
	}
	for _, sh := range shots {
		p := sh.Permit(grants)
		if why := p.Covers(platforms...); why != "" && (directed || p.Confirmed) {
			return fmt.Errorf("кадр «%s» не можна показати в цьому бренді: %s", sh.SourceTitle, why)
		}
	}
	return nil
}
