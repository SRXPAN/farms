package publisher

import (
	"context"

	"farms/internal/audioassets"
	"farms/internal/db"
)

// rights repeats the check of the music and the footage right before an upload.
func (s *Service) rights(ctx context.Context, p db.PublicationDetail) error {
	if err := audioassets.Check(s.Root, p.RenderManifest, p.Platform); err != nil {
		return err
	}
	return s.Store.CheckFootage(ctx, p.VariantID, p.Platform)
}
