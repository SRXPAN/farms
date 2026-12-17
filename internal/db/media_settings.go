package db

import (
	"context"
	"database/sql"
	"errors"
)

// BrandMediaSettings holds per-brand toggles for VAD pause trimming, music, memes, and overlays.
type BrandMediaSettings struct {
	VADTrim, Music, Memes, Overlays bool
}

// GetBrandMediaSettings returns the media toggles for brandID, defaulting all fields to true if not found.
func (s *Store) GetBrandMediaSettings(ctx context.Context, brandID string) (BrandMediaSettings, error) {
	defaults := BrandMediaSettings{VADTrim: true, Music: true, Memes: true, Overlays: true}
	var vad, music, memes, overlays int
	err := s.reader.QueryRowContext(ctx,
		`SELECT vad_trim_enabled, music_enabled, memes_enabled, overlays_enabled FROM brands WHERE id = ?`,
		brandID,
	).Scan(&vad, &music, &memes, &overlays)
	if errors.Is(err, sql.ErrNoRows) {
		return defaults, nil
	}
	if err != nil {
		return BrandMediaSettings{}, err
	}
	return BrandMediaSettings{
		VADTrim:  vad == 1,
		Music:    music == 1,
		Memes:    memes == 1,
		Overlays: overlays == 1,
	}, nil
}
