package db

import "context"

// FootageState is one shot of a video as the final check sees it.
type FootageState struct {
	TopicShot
	Name    string
	Refused string // why the brand may not publish it on one of its platforms, empty when it may
}

// FootageStates lists every shot of a finished montage with its rights on every platform of the brand. Unlike
// CheckFootage it names the shots of the old route whose rights nobody has confirmed too: they may be published by a
// person, but they never approve themselves.
func (s *Store) FootageStates(ctx context.Context, variantID string) ([]FootageState, error) {
	brand, _, shots, err := s.usedFootage(ctx, variantID)
	if err != nil || len(shots) == 0 {
		return nil, err
	}
	grants, err := s.FootageGrants(ctx, brand)
	if err != nil {
		return nil, err
	}
	platforms, err := s.BrandPlatforms(ctx, brand)
	if err != nil {
		return nil, err
	}
	out := make([]FootageState, len(shots))
	for i, sh := range shots {
		out[i] = FootageState{sh, shotName(sh), sh.Permit(grants).Covers(platforms...)}
	}
	return out, nil
}
