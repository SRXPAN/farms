package server

import (
	"net/http"
	"os"
	"path/filepath"

	"farms/internal/runner"
)

// Ways to work that need an adapter Setup does not bring. The page hides them and the server refuses them:
// a buyer must not find out in the middle of a sign-in that there is nothing to sign in with.
var extraWays = []struct{ way, stage, adapter string }{
	{"camoufox", "publisher", "camoufox_browser"},
	{"adb_android", "publisher", "adb_android"},
	{"source_link", "ingestion", "yt_dlp"},
}

// absent lists the ways this copy of the program cannot offer. A checkout has them all.
func (s *Server) absent() []string {
	ways := []string{}
	for _, extra := range extraWays {
		if s.wayMissing(extra.way) != nil {
			ways = append(ways, extra.way)
		}
	}
	return ways
}

func (s *Server) wayMissing(way string) error {
	if s.setup == nil {
		return nil
	}
	for _, extra := range extraWays {
		if extra.way != way {
			continue
		}
		dir := filepath.Join(s.opts.Root, "adapters", extra.stage, extra.adapter)
		if _, err := os.Stat(filepath.Join(dir, "adapter.json")); err != nil {
			return runner.MissingPart(dir)
		}
	}
	return nil
}

// notHere answers a request for a way that is not in this copy of the program.
func (s *Server) notHere(w http.ResponseWriter, way string) bool {
	err := s.wayMissing(way)
	if err != nil {
		writeErr(w, http.StatusConflict, err)
	}
	return err != nil
}
