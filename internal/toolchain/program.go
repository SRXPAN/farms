package toolchain

import (
	"os"
	"path/filepath"
	"strings"
)

// Program finds an optional program: at the path the owner chose, which may be relative to the farm, or in the tools
// folder and PATH. A path that leads nowhere is not replaced by another copy: "" tells about it.
func (l Layout) Program(name, override string) string {
	override = strings.TrimSpace(override)
	if strings.ContainsAny(override, `/\`) || filepath.IsAbs(override) {
		if !filepath.IsAbs(override) {
			override = filepath.Join(l.Root, override)
		}
		if st, err := os.Stat(override); err != nil || st.IsDir() {
			return ""
		}
		return override
	}
	if override != "" {
		name = override
	}
	found, _, err := l.LookPath(name)
	if err != nil {
		return ""
	}
	return found
}
