package components

import (
	"fmt"
	"os"
	"path/filepath"

	"farms/internal/runner"
	"farms/internal/toolchain"
)

// MissingBase names the first part an installed copy needs for any video. It only looks for the files, so that every
// start of a work can afford it. A checkout answers nil: its programs are the business of the developer.
func MissingBase(root string) error {
	if !Managed(root) {
		return nil
	}
	layout := toolchain.Resolve(root)
	for _, name := range []string{"ffmpeg", "ffprobe"} {
		if _, _, err := layout.LookPath(name); err != nil {
			return &runner.MissingPartError{Title: "FFmpeg"}
		}
	}
	for _, adapter := range BaseAdapters {
		dir := filepath.Join(root, filepath.FromSlash(adapter))
		if _, err := os.Stat(filepath.Join(dir, ".venv", runner.EnvMarker)); err != nil {
			return runner.MissingPart(dir)
		}
	}
	return nil
}

// MissingVoice explains that the language of a channel has no voice on this PC.
func MissingVoice(language string) error {
	return fmt.Errorf("%w", &runner.MissingPartError{Title: "Голос " + language})
}
