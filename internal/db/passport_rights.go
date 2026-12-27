package db

import (
	"context"
	"encoding/json"
)

// passportPicks joins the shots of a video with the permissions of its brand and with the choices made for
// its scenes. Replacements, retries and clones change the script, so the last choice is the one described.
type passportPicks struct {
	shots  map[string]TopicShot
	grants func(TopicShot) (kind string, derivatives, attribution bool, platforms []string)
	scenes []struct {
		Need struct {
			Kind string `json:"kind"`
		} `json:"need"`
		Pick *struct {
			Shot   string `json:"shot"`
			By     string `json:"by"`
			Label  string `json:"label"`
			Reason string `json:"reason"`
		} `json:"pick"`
	}
}

func (s *Store) passportPicks(ctx context.Context, brand, script, variantID string) (*passportPicks, error) {
	out := &passportPicks{shots: map[string]TopicShot{}}
	var sb struct {
		Scenes json.RawMessage `json:"scenes"`
	}
	if json.Unmarshal([]byte(script), &sb) == nil && len(sb.Scenes) > 0 {
		_ = json.Unmarshal(sb.Scenes, &out.scenes)
	}
	_, _, shots, err := s.usedFootage(ctx, variantID)
	if err != nil {
		return nil, err
	}
	for _, sh := range shots {
		out.shots[sh.ID] = sh
	}
	known, err := s.FootageGrants(ctx, brand)
	if err != nil {
		return nil, err
	}
	out.grants = func(sh TopicShot) (string, bool, bool, []string) {
		p := sh.Permit(known)
		return p.Kind, p.Derivatives, p.Attribution, p.Platforms
	}
	return out, nil
}

func (p *passportPicks) describe(shot *PassportShot) {
	if sh, ok := p.shots[shot.ShotID]; ok {
		shot.TakenAt, shot.SHA256 = sh.TakenAt, sh.SHA256
		shot.RightsKind, shot.Derivatives, shot.Attribution, shot.Platforms = p.grants(sh)
	}
	if shot.Scene < 1 || shot.Scene > len(p.scenes) {
		return
	}
	sc := p.scenes[shot.Scene-1]
	if sc.Pick == nil {
		return
	}
	shot.Role, shot.ChosenBy, shot.Label = sc.Need.Kind, sc.Pick.By, sc.Pick.Label
	if shot.Reason = sc.Pick.Reason; sc.Pick.Shot != shot.ShotID {
		shot.Reason = "продовження сцени за тими самими правилами"
	}
}
