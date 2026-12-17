package toolchain

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestResolveLookPathEnvAndFonts(t *testing.T) {
	root := t.TempDir()
	ytDir := filepath.Join(root, "tools", "yt-dlp")
	ruffDir := filepath.Join(root, "tools", "ruff")
	pyDir := filepath.Join(root, "tools", "python")
	cacheDir := filepath.Join(root, "tools", "python-cache")
	modelsDir := filepath.Join(root, "tools", "models")
	fontsDir := filepath.Join(root, "data", "assets", "fonts")
	for _, d := range []string{ytDir, ruffDir, pyDir, cacheDir, modelsDir, fontsDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	binName := "yt-dlp"
	if runtime.GOOS == "windows" {
		binName = "yt-dlp.exe"
	}
	bundledBin := filepath.Join(ytDir, binName)
	if err := os.WriteFile(bundledBin, []byte("stub"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Put another yt-dlp in fake system PATH to confirm bundled wins.
	sysDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(sysDir, binName), []byte("sys"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", sysDir)

	// Add valid fonts and ignore non-font / empty files.
	if err := os.WriteFile(filepath.Join(fontsDir, "Rubik.ttf"), []byte("font-data"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fontsDir, "Montserrat-Bold.ttf"), []byte("font-data"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fontsDir, "Empty.ttf"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fontsDir, "OFL.txt"), []byte("license"), 0o644); err != nil {
		t.Fatal(err)
	}

	layout := Resolve(root)
	if layout.PythonInstallDir != pyDir || layout.PythonCacheDir != cacheDir || layout.ModelsDir != modelsDir {
		t.Fatalf("unexpected tool dirs: install=%q cache=%q models=%q", layout.PythonInstallDir, layout.PythonCacheDir, layout.ModelsDir)
	}

	gotPath, src, err := layout.LookPath("yt-dlp")
	if err != nil {
		t.Fatalf("LookPath failed: %v", err)
	}
	if src != SourceBundled || gotPath != bundledBin {
		t.Fatalf("LookPath = (%q, %s), want (%q, bundled)", gotPath, src, bundledBin)
	}

	// Sibling folder named tools-extra must NOT match IsBundledPath.
	if layout.IsBundledPath(filepath.Join(root, "tools-extra", binName)) {
		t.Fatalf("IsBundledPath false positive on tools-extra")
	}

	// Test case-insensitive Windows Path merging without duplicate PATH keys.
	baseEnv := []string{"Path=" + sysDir + string(os.PathListSeparator) + ytDir, "OTHER=1"}
	mergedEnv := layout.Env(baseEnv)
	pathKeys := 0
	var pathVal string
	for _, kv := range mergedEnv {
		k, v, _ := strings.Cut(kv, "=")
		if strings.EqualFold(k, "PATH") {
			pathKeys++
			pathVal = v
		}
	}
	if pathKeys != 1 {
		t.Fatalf("expected 1 PATH key, got %d (%v)", pathKeys, mergedEnv)
	}
	if !strings.HasPrefix(pathVal, ytDir) {
		t.Fatalf("expected bundled dir first in PATH, got %q", pathVal)
	}
	if !slices.Contains(mergedEnv, "UV_PYTHON_INSTALL_DIR="+pyDir) {
		t.Fatalf("missing UV_PYTHON_INSTALL_DIR in %v", mergedEnv)
	}
	if !slices.Contains(mergedEnv, "UV_CACHE_DIR="+cacheDir) {
		t.Fatalf("missing UV_CACHE_DIR in %v", mergedEnv)
	}
	if !slices.Contains(mergedEnv, "HF_HOME="+modelsDir) {
		t.Fatalf("missing HF_HOME in %v", mergedEnv)
	}

	// Caller override for UV_CACHE_DIR and HF_HOME must be respected.
	customCache := filepath.Join(root, "custom-cache")
	customModels := filepath.Join(root, "custom-models")
	overrideEnv := layout.Env([]string{"UV_CACHE_DIR=" + customCache, "HF_HOME=" + customModels})
	if !slices.Contains(overrideEnv, "UV_CACHE_DIR="+customCache) || slices.Contains(overrideEnv, "UV_CACHE_DIR="+cacheDir) {
		t.Fatalf("caller UV_CACHE_DIR override not respected: %v", overrideEnv)
	}
	if !slices.Contains(overrideEnv, "HF_HOME="+customModels) || slices.Contains(overrideEnv, "HF_HOME="+modelsDir) {
		t.Fatalf("caller HF_HOME override not respected: %v", overrideEnv)
	}

	fonts, err := layout.FontFiles()
	if err != nil {
		t.Fatalf("FontFiles error: %v", err)
	}
	wantFonts := []string{"Montserrat-Bold.ttf", "Rubik.ttf"}
	if !slices.Equal(fonts, wantFonts) {
		t.Fatalf("FontFiles = %v, want %v", fonts, wantFonts)
	}
}

func TestDetectHardwareModes(t *testing.T) {
	ctx := context.Background()

	t.Run("auto nvidia healthy", func(t *testing.T) {
		deps := ProbeDeps{
			GOOS:   "windows",
			GOARCH: "amd64",
			LookPath: func(file string) (string, error) {
				return `C:\bin\` + file + `.exe`, nil
			},
			Run: func(_ context.Context, name string, _ ...string) (string, error) {
				if name == "nvidia-smi" {
					return "NVIDIA GeForce RTX 5070, 12227 MiB, 572.16", nil
				}
				return "", nil
			},
		}
		prof, err := DetectHardware(ctx, "auto", deps)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if prof.EffectiveDevice != "cuda" || prof.GPUVendor != "nvidia" || prof.VideoEncoder != "h264_nvenc" {
			t.Fatalf("unexpected profile: %+v", prof)
		}
	})

	t.Run("auto blackwell old driver falls back to cpu with warning", func(t *testing.T) {
		deps := ProbeDeps{
			GOOS:   "windows",
			GOARCH: "amd64",
			LookPath: func(file string) (string, error) {
				return file, nil
			},
			Run: func(_ context.Context, name string, _ ...string) (string, error) {
				if name == "nvidia-smi" {
					return "NVIDIA GeForce RTX 5070, 12227 MiB, 566.36", nil
				}
				return "", nil
			},
		}
		prof, err := DetectHardware(ctx, "auto", deps)
		if err != nil {
			t.Fatalf("auto mode should fallback instead of error: %v", err)
		}
		if prof.EffectiveDevice != "cpu" || prof.VideoEncoder != "libx264" || prof.Warning == "" {
			t.Fatalf("unexpected fallback profile: %+v", prof)
		}
	})

	t.Run("auto windows amd amf success and failure fallback", func(t *testing.T) {
		amfWorks := true
		deps := ProbeDeps{
			GOOS:   "windows",
			GOARCH: "amd64",
			LookPath: func(file string) (string, error) {
				if file == "nvidia-smi" {
					return "", errors.New("not found")
				}
				return file, nil
			},
			Run: func(_ context.Context, name string, args ...string) (string, error) {
				if name == "powershell" {
					return "GPU=AMD Radeon RX 6600 XT|DRV=32.0.21030.2001", nil
				}
				if name == "ffmpeg" && !amfWorks {
					return "amf init failed", errors.New("exit 1")
				}
				return "", nil
			},
		}

		prof, err := DetectHardware(ctx, "auto", deps)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if prof.EffectiveDevice != "cpu" || prof.GPUVendor != "amd" || prof.VideoEncoder != "h264_amf" || prof.GPUName != "AMD Radeon RX 6600 XT" {
			t.Fatalf("unexpected AMD profile: %+v", prof)
		}

		amfWorks = false
		prof2, err := DetectHardware(ctx, "auto", deps)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if prof2.VideoEncoder != "libx264" {
			t.Fatalf("expected libx264 fallback when h264_amf fails, got %+v", prof2)
		}
	})

	t.Run("auto macos arm64 uses mps and videotoolbox", func(t *testing.T) {
		deps := ProbeDeps{
			GOOS:   "darwin",
			GOARCH: "arm64",
			LookPath: func(file string) (string, error) {
				if file == "ffmpeg" {
					return "/opt/homebrew/bin/ffmpeg", nil
				}
				return "", errors.New("not found")
			},
			Run: func(_ context.Context, _ string, _ ...string) (string, error) {
				return "", nil
			},
		}
		prof, err := DetectHardware(ctx, "auto", deps)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if prof.EffectiveDevice != "mps" || prof.GPUVendor != "apple" || prof.VideoEncoder != "h264_videotoolbox" {
			t.Fatalf("unexpected macOS profile: %+v", prof)
		}
	})

	t.Run("auto linux cpu fallback", func(t *testing.T) {
		deps := ProbeDeps{
			GOOS:   "linux",
			GOARCH: "amd64",
			LookPath: func(_ string) (string, error) {
				return "", errors.New("not found")
			},
			Run: func(_ context.Context, _ string, _ ...string) (string, error) {
				return "", errors.New("not found")
			},
		}
		prof, err := DetectHardware(ctx, "auto", deps)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if prof.EffectiveDevice != "cpu" || prof.GPUVendor != "none" || prof.VideoEncoder != "libx264" {
			t.Fatalf("unexpected CPU profile: %+v", prof)
		}
	})

	t.Run("explicit cuda requires nvidia-smi", func(t *testing.T) {
		deps := ProbeDeps{
			GOOS:     "windows",
			GOARCH:   "amd64",
			LookPath: func(_ string) (string, error) { return "", errors.New("missing") },
		}
		if _, err := DetectHardware(ctx, "cuda", deps); err == nil {
			t.Fatalf("expected error when cuda requested without nvidia-smi")
		}
	})

	t.Run("explicit mps on non-darwin warns and falls back to cpu", func(t *testing.T) {
		deps := ProbeDeps{GOOS: "windows", GOARCH: "amd64"}
		prof, err := DetectHardware(ctx, "mps", deps)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if prof.EffectiveDevice != "cpu" || prof.Warning == "" {
			t.Fatalf("expected warning + cpu fallback, got %+v", prof)
		}
	})

	t.Run("explicit cpu skips probes", func(t *testing.T) {
		prof, err := DetectHardware(ctx, "cpu", ProbeDeps{GOOS: "windows", GOARCH: "amd64"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if prof.EffectiveDevice != "cpu" || prof.VideoEncoder != "libx264" {
			t.Fatalf("unexpected cpu profile: %+v", prof)
		}
	})
}

func TestFilterAllowedEnvExcludesAllSecrets(t *testing.T) {
	secrets := []string{
		"LLM_API_KEY",
		"PROXY_YT_1",
		"TELEGRAM_BOT_TOKEN",
		"META_ACCESS_TOKEN",
		"TRACKER_PULL_TOKEN",
		"TRACKER_SIGNING_SECRET",
		"PEXELS_API_KEY",
		"PIXABAY_API_KEY",
		"LOCAL_LLM_API_KEY",
	}
	src := []string{"PATH=C:\\Windows\\System32", "PYTHONUTF8=1"}
	for _, k := range secrets {
		val := "secret-" + strings.ToLower(k)
		src = append(src, k+"="+val)
		t.Setenv(k, val)
	}
	filtered := FilterAllowedEnv(src)
	adapterEnv := Resolve(t.TempDir()).Env(nil)
	for _, envSlice := range [][]string{filtered, adapterEnv} {
		for _, k := range secrets {
			for _, kv := range envSlice {
				name, _, _ := strings.Cut(kv, "=")
				if strings.EqualFold(strings.TrimSpace(name), k) {
					t.Fatalf("secret %s leaked into adapter environment: %v", k, envSlice)
				}
			}
		}
	}
	if !slices.Contains(filtered, "PYTHONUTF8=1") {
		t.Fatalf("expected PYTHONUTF8=1 in filtered env: %v", filtered)
	}
}
