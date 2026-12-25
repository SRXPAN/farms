package audioassets

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
)

// DisabledPath is where the studio stores switched-off assets as {"kind/name": true}.
func DisabledPath(root string) string {
	return filepath.Join(root, "data", "assets", ".disabled.json")
}

// Disabled returns the assets the owner switched off in the studio. A missing or unreadable file
// disables nothing; the same map gates selection for a render and the check before delivery.
func Disabled(root string) map[string]bool {
	out := map[string]bool{}
	f, err := os.Open(DisabledPath(root))
	if err != nil {
		return out
	}
	defer f.Close()
	if raw, err := io.ReadAll(io.LimitReader(f, 1<<20)); err == nil {
		_ = json.Unmarshal(raw, &out)
	}
	return out
}
