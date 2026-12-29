package server

import (
	"context"
	"path/filepath"
	"strings"

	"farms/internal/db"
	"farms/internal/outbox"
)

// Disk Guard removes rendered files from temp/ after a week, while the exported package keeps its
// own copy of the video and the cover. These helpers let the gallery play that copy.

// packageDirs maps each variant to an Outbox folder that still holds its video.
func (s *Server) packageDirs(ctx context.Context, variantIDs []string) (map[string]string, error) {
	pubs, err := s.opts.Store.ListVariantPackages(ctx, variantIDs)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(pubs))
	for _, p := range pubs {
		if out[p.VariantID] != "" {
			continue
		}
		if dir, _, _, err := outbox.PackageDir(s.opts.Root, p); err == nil && s.available(filepath.Join(dir, "video.mp4")) {
			out[p.VariantID] = dir
		}
	}
	return out, nil
}

// previews reports which files a browser can open for each variant.
func (s *Server) previews(ctx context.Context, list []db.VariantView) ([]variantPreview, error) {
	out := make([]variantPreview, len(list))
	var gone []string
	for i, v := range list {
		out[i] = s.preview(v)
		if (!out[i].Video || !out[i].Cover) && v.PubID != "" {
			gone = append(gone, v.ID)
		}
	}
	dirs, err := s.packageDirs(ctx, gone)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if dir := dirs[out[i].ID]; dir != "" {
			out[i].Video = true
			out[i].Cover = out[i].Cover || s.available(filepath.Join(dir, "cover.jpg"))
		}
	}
	for i := range out {
		for _, p := range []**string{&out[i].VideoPath, &out[i].CoverPath} {
			if *p != nil {
				short := s.withoutRoot(**p)
				*p = &short
			}
		}
	}
	return out, nil
}

// withoutRoot leaves the place inside the farm. Where the farm itself lies tells the name of the Windows account,
// and only «Збірка» shows it.
func (s *Server) withoutRoot(text string) string {
	root := filepath.Clean(s.opts.Root)
	if len(root) < 4 { // a drive letter would cut every path
		return text
	}
	for _, form := range []string{root, filepath.ToSlash(root)} {
		text = strings.ReplaceAll(text, form+string(filepath.Separator), "")
		text = strings.ReplaceAll(text, form+"/", "")
		text = strings.ReplaceAll(text, form, "папка ферми")
	}
	return text
}

// mediaPath returns the rendered file of a variant, or its copy in the Outbox package.
func (s *Server) mediaPath(ctx context.Context, v db.VariantView, rendered, name string) string {
	if s.available(rendered) {
		return rendered
	}
	dirs, err := s.packageDirs(ctx, []string{v.ID})
	if err != nil || dirs[v.ID] == "" {
		return rendered
	}
	return filepath.Join(dirs[v.ID], name)
}
