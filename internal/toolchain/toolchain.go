// Package toolchain resolves bundled portable binaries under tools/, configures isolated subprocess environments, and auto-detects host hardware capabilities.
package toolchain

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// ToolSource identifies whether a binary was resolved from the bundled tools/ directory or system PATH.
type ToolSource string

const (
	SourceBundled ToolSource = "bundled"
	SourceSystem  ToolSource = "system"
)

// Layout describes resolved portable tool directories, Python environment paths, ML models, and fonts.
type Layout struct {
	Root             string
	ToolsDir         string
	BinDirs          []string
	PythonInstallDir string
	PythonCacheDir   string
	ModelsDir        string
	FontsDir         string
}

var bundledSubdirs = []string{"bin", "ffmpeg", filepath.Join("ffmpeg", "bin"), "yt-dlp", "exiftool", "uv", "ruff", "adb", "platform-tools", "scrcpy", "sing-box", "."}

func absOrClean(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return filepath.Clean(p)
}

// Resolve inspects root (and falls back near the running executable) to locate portable tools, Python dirs, and fonts.
func Resolve(root string) Layout {
	if strings.TrimSpace(root) == "" {
		root = "."
	}
	absRoot := absOrClean(root)
	layout := Layout{
		Root:     absRoot,
		FontsDir: filepath.Join(absRoot, "data", "assets", "fonts"),
	}

	toolsDir := findToolsDir(absRoot)
	if toolsDir == "" {
		return layout
	}
	layout.ToolsDir = toolsDir

	seen := make(map[string]struct{})
	for _, sub := range bundledSubdirs {
		cand := toolsDir
		if sub != "." {
			cand = filepath.Join(toolsDir, sub)
		}
		norm := normalizePathKey(cand)
		if !isExistingDir(cand) {
			continue
		}
		if _, ok := seen[norm]; ok {
			continue
		}
		seen[norm] = struct{}{}
		layout.BinDirs = append(layout.BinDirs, cand)
	}

	if pyDir := filepath.Join(toolsDir, "python"); isExistingDir(pyDir) {
		layout.PythonInstallDir = pyDir
	}
	if pyCache := filepath.Join(toolsDir, "python-cache"); isExistingDir(pyCache) {
		layout.PythonCacheDir = pyCache
	}
	if modelsDir := filepath.Join(toolsDir, "models"); isExistingDir(modelsDir) {
		layout.ModelsDir = modelsDir
	}
	return layout
}

func findToolsDir(absRoot string) string {
	candidates := []string{filepath.Join(absRoot, "tools")}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(exeDir, "tools"),
			filepath.Join(filepath.Dir(exeDir), "tools"),
		)
	}
	for _, cand := range candidates {
		if isExistingDir(cand) {
			return filepath.Clean(cand)
		}
	}
	return ""
}

func isExistingDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func normalizePathKey(p string) string {
	cleaned := filepath.Clean(p)
	if runtime.GOOS == "windows" {
		return strings.ToLower(cleaned)
	}
	return cleaned
}

// IsBundledPath reports whether p resides inside Layout.ToolsDir.
func (l Layout) IsBundledPath(p string) bool {
	if l.ToolsDir == "" || strings.TrimSpace(p) == "" {
		return false
	}
	toolsKey := normalizePathKey(absOrClean(l.ToolsDir))
	targetKey := normalizePathKey(absOrClean(p))
	if targetKey == toolsKey {
		return true
	}
	sep := string(os.PathSeparator)
	if !strings.HasSuffix(toolsKey, sep) {
		toolsKey += sep
	}
	return strings.HasPrefix(targetKey, toolsKey)
}

// LookPath resolves name by prioritizing bundled directories before falling back to system PATH.
func (l Layout) LookPath(name string) (string, ToolSource, error) {
	if strings.TrimSpace(name) == "" {
		return "", "", errors.New("порожнє ім'я бінарника")
	}
	if !strings.ContainsAny(name, `/\`) {
		for _, dir := range l.BinDirs {
			if found, ok := findExecutableInDir(dir, name); ok {
				return found, SourceBundled, nil
			}
		}
	}
	found, err := exec.LookPath(name)
	if err != nil {
		return "", "", err
	}
	found = absOrClean(found)
	if l.IsBundledPath(found) {
		return found, SourceBundled, nil
	}
	return found, SourceSystem, nil
}

func findExecutableInDir(dir, name string) (string, bool) {
	candidates := []string{name}
	if runtime.GOOS == "windows" && filepath.Ext(name) == "" {
		candidates = []string{name + ".exe", name + ".cmd", name + ".bat", name}
	}
	for _, cand := range candidates {
		full := filepath.Join(dir, cand)
		info, err := os.Stat(full)
		if err != nil || info.IsDir() || (runtime.GOOS != "windows" && info.Mode()&0o111 == 0) {
			continue
		}
		return full, true
	}
	return "", false
}

func (l Layout) extraEnvVars() [][2]string {
	var pairs [][2]string
	if l.PythonInstallDir != "" {
		pairs = append(pairs, [2]string{"UV_PYTHON_INSTALL_DIR", l.PythonInstallDir})
	}
	if l.PythonCacheDir != "" {
		pairs = append(pairs, [2]string{"UV_CACHE_DIR", l.PythonCacheDir})
	}
	if l.ModelsDir != "" {
		pairs = append(pairs, [2]string{"HF_HOME", l.ModelsDir})
	}
	return pairs
}

var adapterEnvAllowlist = map[string]bool{
	"PATH": true, "PATHEXT": true, "SYSTEMROOT": true, "WINDIR": true, "COMSPEC": true,
	"SYSTEMDRIVE": true, "TEMP": true, "TMP": true, "LOCALAPPDATA": true, "APPDATA": true,
	"PROGRAMDATA": true, "PROGRAMFILES": true, "PROGRAMFILES(X86)": true, "COMMONPROGRAMFILES": true,
	"USERPROFILE": true, "HOMEDRIVE": true, "HOMEPATH": true, "USERNAME": true, "COMPUTERNAME": true,
	"OS": true, "NUMBER_OF_PROCESSORS": true, "PROCESSOR_ARCHITECTURE": true, "PROCESSOR_IDENTIFIER": true,
	"HOME": true, "LANG": true, "LC_ALL": true, "LC_CTYPE": true,
	"PYTHONUTF8": true, "PYTHONIOENCODING": true,
	"UV_PYTHON_INSTALL_DIR": true, "UV_CACHE_DIR": true, "UV_OFFLINE": true,
	"HF_HOME": true, "HF_HUB_OFFLINE": true, "TRANSFORMERS_OFFLINE": true,
	"ANDROID_HOME": true, "ANDROID_SDK_ROOT": true, "ADB_PATH": true, "SCRCPY_PATH": true, "FFMPEG_PATH": true,
	"YTDLP_POT_PROVIDER_URL": true,
}

func isTestBinary() bool {
	if len(os.Args) == 0 {
		return false
	}
	exe := strings.ToLower(os.Args[0])
	return strings.HasSuffix(exe, ".test") || strings.HasSuffix(exe, ".test.exe")
}

// FilterAllowedEnv returns only minimal OS/runtime environment variables safe for adapter subprocesses.
// All API keys, tokens, proxy credentials, and host secrets are excluded by default.
func FilterAllowedEnv(src []string) []string {
	inTest := isTestBinary()
	out := make([]string, 0, len(src))
	for _, kv := range src {
		k, _, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		upper := strings.ToUpper(strings.TrimSpace(k))
		if adapterEnvAllowlist[upper] || (inTest && (strings.HasPrefix(upper, "GO_WANT_") || strings.HasPrefix(upper, "PIPE_"))) {
			out = append(out, kv)
		}
	}
	return out
}

// Env returns a process environment slice with bundled BinDirs prepended to PATH
// and default UV_PYTHON_INSTALL_DIR, UV_CACHE_DIR, and HF_HOME populated when unset.
// When base is empty, the host environment is filtered through FilterAllowedEnv.
func (l Layout) Env(base []string) []string {
	var env []string
	if len(base) > 0 {
		env = append([]string(nil), base...)
	} else {
		env = FilterAllowedEnv(os.Environ())
	}
	if len(l.BinDirs) > 0 {
		pathIdx, pathKey, existingPath := -1, "PATH", ""
		for i, kv := range env {
			if k, v, ok := strings.Cut(kv, "="); ok && strings.EqualFold(k, "PATH") {
				pathIdx, pathKey, existingPath = i, k, v
				break
			}
		}
		entry := pathKey + "=" + mergePathList(l.BinDirs, existingPath)
		if pathIdx >= 0 {
			env[pathIdx] = entry
		} else {
			env = append(env, entry)
		}
	}
	for _, kv := range l.extraEnvVars() {
		if !hasEnvKey(env, kv[0]) {
			env = append(env, kv[0]+"="+kv[1])
		}
	}
	return env
}

// ActivateProcess updates the current Go process PATH and bundled cache/model environment variables.
func (l Layout) ActivateProcess() error {
	if len(l.BinDirs) > 0 {
		current := os.Getenv("PATH")
		if merged := mergePathList(l.BinDirs, current); merged != current {
			if err := os.Setenv("PATH", merged); err != nil {
				return err
			}
		}
	}
	for _, kv := range l.extraEnvVars() {
		if _, ok := os.LookupEnv(kv[0]); !ok {
			if err := os.Setenv(kv[0], kv[1]); err != nil {
				return err
			}
		}
	}
	return nil
}

// FontFiles returns sorted base names of non-empty .ttf/.otf fonts in FontsDir.
func (l Layout) FontFiles() ([]string, error) {
	if l.FontsDir == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(l.FontsDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var fonts []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(entry.Name()))
		if ext != ".ttf" && ext != ".otf" {
			continue
		}
		info, infoErr := entry.Info()
		if infoErr != nil || info.Size() <= 0 {
			continue
		}
		fonts = append(fonts, entry.Name())
	}
	sort.Strings(fonts)
	return fonts, nil
}

func mergePathList(prepend []string, existing string) string {
	seen := make(map[string]struct{})
	var parts []string
	add := func(dir string) {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			return
		}
		key := normalizePathKey(dir)
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		parts = append(parts, dir)
	}
	for _, d := range prepend {
		add(d)
	}
	for _, d := range filepath.SplitList(existing) {
		add(d)
	}
	return strings.Join(parts, string(os.PathListSeparator))
}

func hasEnvKey(env []string, key string) bool {
	for _, kv := range env {
		k, _, ok := strings.Cut(kv, "=")
		if ok && strings.EqualFold(k, key) {
			return true
		}
	}
	return false
}
