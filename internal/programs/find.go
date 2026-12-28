package programs

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"farms/internal/toolchain"
)

// Found is a copy of a program on this computer.
type Found struct{ Path, Where string }

// Find looks where the archives and the installers of the program put it. Nothing is started: a file from «Завантаження»
// runs only after the owner has chosen it.
func Find(root, key string) []Found {
	p, ok := known[key]
	if !ok {
		return nil
	}
	var out []Found
	seen := map[string]bool{}
	add := func(file, where string) {
		full, err := filepath.Abs(file)
		if err != nil || !p.name.MatchString(filepath.Base(full)) || seen[strings.ToLower(full)] {
			return
		}
		if st, err := os.Stat(full); err != nil || st.IsDir() || runtime.GOOS == "windows" && fits(full) != nil {
			return
		}
		seen[strings.ToLower(full)] = true
		out = append(out, Found{full, where})
	}
	glob := func(where string, parts ...string) {
		if parts[0] == "" {
			return
		}
		files, _ := filepath.Glob(filepath.Join(parts...))
		slices.Reverse(files) // the later version first
		for _, file := range files {
			add(file, where)
		}
	}
	anyName := strings.TrimSuffix(p.file, ".exe") + "*.exe"
	if auto := Resolve(root, key, ""); auto != "" {
		add(auto, "Програма знаходить цю копію сама")
	}
	home, _ := os.UserHomeDir()
	glob("Папка програми", toolchain.Resolve(root).ToolsDir, "*", anyName)
	if key == "ADB_PATH" {
		for _, sdk := range []string{os.Getenv("ANDROID_HOME"), os.Getenv("ANDROID_SDK_ROOT"), under("LOCALAPPDATA", "Android", "Sdk")} {
			glob("Android SDK", sdk, "platform-tools", p.file)
		}
	}
	for _, folder := range p.folders {
		folder = filepath.FromSlash(folder)
		glob("Встановлені програми", os.Getenv("ProgramFiles"), folder, anyName)
		glob("Встановлені програми", under("LOCALAPPDATA", "Programs"), folder, anyName)
		glob("Диск "+os.Getenv("SystemDrive"), under("SystemDrive", ""), folder, anyName)
		glob("Завантаження", home, "Downloads", folder, anyName)
	}
	glob("Завантаження", home, "Downloads", anyName)
	glob("winget", under("LOCALAPPDATA", "Microsoft", "WinGet", "Links"), p.file)
	glob("Scoop", home, "scoop", "shims", p.file)
	glob("Chocolatey", under("ProgramData", "chocolatey", "bin"), p.file)
	return out[:min(len(out), 12)]
}

func under(variable string, parts ...string) string {
	base := os.Getenv(variable)
	if base == "" {
		return ""
	}
	return filepath.Join(append([]string{base + string(os.PathSeparator)}, parts...)...)
}
