package publisher

import (
	"context"
	"path/filepath"

	"farms/internal/audioassets"
	"farms/internal/db"
	"farms/internal/outbox"
)

// rights repeats, right before an upload, the check of the music, of the footage and of the approved file.
func (s *Service) rights(ctx context.Context, p db.PublicationDetail) error {
	if err := audioassets.Check(s.Root, p.RenderManifest, p.Platform); err != nil {
		return err
	}
	if p.CommitPointReached != 0 { // the platform already has the file, the answer about it must be read
		return s.Store.CheckFootage(ctx, p.VariantID, p.Platform)
	}
	video, err := s.videoOf(p)
	if err != nil {
		return err
	}
	return s.Store.ClearDelivery(ctx, db.Delivery{VariantID: p.VariantID, VideoPath: video, Platform: p.Platform}, s.now, s.Refresh)
}

// videoOf is the file that is really sent: the package of the Outbox after an export, the render before it.
func (s Service) videoOf(p db.PublicationDetail) (string, error) {
	video := p.VideoPath
	if p.Status == "EXPORTED" {
		dir, _, _, err := outbox.PackageDir(s.Root, p)
		if err != nil {
			return "", err
		}
		video = filepath.Join(dir, "video.mp4")
	}
	if !filepath.IsAbs(video) {
		video = filepath.Join(s.Root, video)
	}
	return video, nil
}
