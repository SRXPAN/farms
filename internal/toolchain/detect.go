package toolchain

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// ProbeDeps injects OS, executable lookup, and command runner dependencies for hardware detection.
type ProbeDeps struct {
	GOOS     string
	GOARCH   string
	LookPath func(file string) (string, error)
	Run      func(ctx context.Context, name string, args ...string) (string, error)
}

// HardwareProfile describes resolved ML acceleration device and FFmpeg H.264 encoder capabilities.
type HardwareProfile struct {
	OS              string `json:"os"`
	Arch            string `json:"arch"`
	RequestedDevice string `json:"requested_device"`
	EffectiveDevice string `json:"effective_device"`
	GPUVendor       string `json:"gpu_vendor"`
	GPUName         string `json:"gpu_name"`
	GPUDriver       string `json:"gpu_driver"`
	VideoEncoder    string `json:"video_encoder"`
	Warning         string `json:"warning,omitempty"`
}

// CheckBlackwellDriver validates NVIDIA driver >= 570 for Blackwell (RTX 50xx / sm_120) GPUs.
func CheckBlackwellDriver(csvLine string) (string, bool) {
	parts := strings.Split(csvLine, ",")
	if len(parts) < 3 {
		return "", false
	}
	gpuName := strings.ToUpper(strings.TrimSpace(parts[0]))
	if !strings.Contains(gpuName, "RTX 50") && !strings.Contains(gpuName, "BLACKWELL") {
		return "", false
	}
	drv := strings.TrimSpace(parts[2])
	majorStr, _, _ := strings.Cut(drv, ".")
	major, err := strconv.Atoi(majorStr)
	if err != nil {
		return "", false
	}
	if major < 570 {
		return fmt.Sprintf("для Blackwell (sm_120 / CUDA 12.8) потрібен драйвер NVIDIA >= 570, встановлено %s", drv), true
	}
	return "", false
}

// DetectHardware probes the host OS, GPU vendor, and working FFmpeg hardware encoder.
func DetectHardware(ctx context.Context, requested string, deps ProbeDeps) (HardwareProfile, error) {
	deps = fillProbeDeps(deps)
	req := strings.ToLower(strings.TrimSpace(requested))
	if req == "" {
		req = "auto"
	}

	prof := HardwareProfile{
		OS:              deps.GOOS,
		Arch:            deps.GOARCH,
		RequestedDevice: req,
		EffectiveDevice: "cpu",
		GPUVendor:       "none",
		VideoEncoder:    "libx264",
	}

	switch req {
	case "cpu":
		return prof, nil

	case "mps":
		if deps.GOOS == "darwin" && deps.GOARCH == "arm64" {
			prof.EffectiveDevice = "mps"
			prof.GPUVendor = "apple"
			prof.GPUName = "Apple Silicon"
			prof.VideoEncoder = probeEncoder(ctx, deps, "h264_videotoolbox")
			return prof, nil
		}
		prof.Warning = "HARDWARE_DEVICE=mps доступний лише на macOS Apple Silicon"
		return prof, nil

	case "cuda":
		line, drv, err := probeNvidiaSMI(ctx, deps)
		if err != nil {
			return prof, err
		}
		if msg, bad := CheckBlackwellDriver(line); bad {
			return prof, fmt.Errorf("%s — %s", line, msg)
		}
		prof.EffectiveDevice = "cuda"
		prof.GPUVendor = "nvidia"
		prof.GPUName = line
		prof.GPUDriver = drv
		prof.VideoEncoder = probeEncoder(ctx, deps, "h264_nvenc")
		return prof, nil

	case "auto":
		if line, drv, err := probeNvidiaSMI(ctx, deps); err == nil {
			if msg, bad := CheckBlackwellDriver(line); bad {
				prof.GPUVendor = "nvidia"
				prof.GPUName = line
				prof.GPUDriver = drv
				prof.Warning = fmt.Sprintf("%s — %s (auto fallback на cpu / libx264)", line, msg)
				return prof, nil
			}
			prof.EffectiveDevice = "cuda"
			prof.GPUVendor = "nvidia"
			prof.GPUName = line
			prof.GPUDriver = drv
			prof.VideoEncoder = probeEncoder(ctx, deps, "h264_nvenc")
			return prof, nil
		}

		if deps.GOOS == "darwin" && deps.GOARCH == "arm64" {
			prof.EffectiveDevice = "mps"
			prof.GPUVendor = "apple"
			prof.GPUName = "Apple Silicon"
			prof.VideoEncoder = probeEncoder(ctx, deps, "h264_videotoolbox")
			return prof, nil
		}

		if deps.GOOS == "windows" {
			if name, drv, vendor, candidate := probeWindowsGPU(ctx, deps); name != "" {
				prof.GPUVendor = vendor
				prof.GPUName = name
				prof.GPUDriver = drv
				if candidate != "" {
					prof.VideoEncoder = probeEncoder(ctx, deps, candidate)
				}
				return prof, nil
			}
		}
		return prof, nil

	default:
		return prof, fmt.Errorf("непідтримуваний HARDWARE_DEVICE: %q", requested)
	}
}

func fillProbeDeps(deps ProbeDeps) ProbeDeps {
	if deps.GOOS == "" {
		deps.GOOS = runtime.GOOS
	}
	if deps.GOARCH == "" {
		deps.GOARCH = runtime.GOARCH
	}
	if deps.LookPath == nil {
		deps.LookPath = exec.LookPath
	}
	if deps.Run == nil {
		deps.Run = func(ctx context.Context, name string, args ...string) (string, error) {
			cmd := exec.CommandContext(ctx, name, args...)
			cmd.WaitDelay = 2 * time.Second
			var out bytes.Buffer
			cmd.Stdout = &out
			cmd.Stderr = &out
			err := cmd.Run()
			return strings.TrimSpace(out.String()), err
		}
	}
	return deps
}

func probeNvidiaSMI(ctx context.Context, deps ProbeDeps) (line, driver string, err error) {
	if _, lookErr := deps.LookPath("nvidia-smi"); lookErr != nil {
		return "", "", fmt.Errorf("HARDWARE_DEVICE=cuda, але nvidia-smi не знайдено в PATH")
	}
	runCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, runErr := deps.Run(runCtx, "nvidia-smi", "--query-gpu=name,memory.total,driver_version", "--format=csv,noheader")
	if runErr != nil {
		return "", "", fmt.Errorf("помилка nvidia-smi: %s", formatErr(runErr, out))
	}
	first := firstNonEmptyLine(out)
	parts := strings.Split(first, ",")
	if len(parts) >= 3 {
		driver = strings.TrimSpace(parts[2])
	}
	return first, driver, nil
}

func probeWindowsGPU(ctx context.Context, deps ProbeDeps) (name, driver, vendor, encoder string) {
	if _, err := deps.LookPath("powershell"); err != nil {
		return "", "", "", ""
	}
	runCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	script := `$g = Get-CimInstance Win32_VideoController -ErrorAction SilentlyContinue | Where-Object { $_.Name -notmatch 'Basic|Remote|Virtual|Parsec' } | Select-Object -First 1; if ($g) { Write-Output ('GPU=' + $g.Name + '|DRV=' + $g.DriverVersion) }`
	out, err := deps.Run(runCtx, "powershell", "-NoProfile", "-NonInteractive", "-Command", script)
	if err != nil {
		return "", "", "", ""
	}

	for _, rawLine := range strings.Split(out, "\n") {
		trimmed := strings.TrimSpace(rawLine)
		if !strings.HasPrefix(trimmed, "GPU=") {
			continue
		}
		payload := strings.TrimPrefix(trimmed, "GPU=")
		gpuName, gpuDrv, _ := strings.Cut(payload, "|DRV=")
		gpuName = strings.TrimSpace(gpuName)
		gpuDrv = strings.TrimSpace(gpuDrv)
		if gpuName == "" {
			continue
		}
		vendor, encoder = classifyGPUVendor(gpuName)
		return gpuName, gpuDrv, vendor, encoder
	}
	return "", "", "", ""
}

func classifyGPUVendor(gpuName string) (vendor, encoder string) {
	upper := strings.ToUpper(gpuName)
	switch {
	case strings.Contains(upper, "NVIDIA"):
		return "nvidia", "h264_nvenc"
	case strings.Contains(upper, "AMD") || strings.Contains(upper, "RADEON"):
		return "amd", "h264_amf"
	case strings.Contains(upper, "INTEL") || strings.Contains(upper, "ARC") || strings.Contains(upper, "IRIS") || strings.Contains(upper, "UHD"):
		return "intel", "h264_qsv"
	default:
		return "unknown", ""
	}
}

func probeEncoder(ctx context.Context, deps ProbeDeps, candidate string) string {
	if candidate == "" {
		return "libx264"
	}
	if _, err := deps.LookPath("ffmpeg"); err != nil {
		return "libx264"
	}
	runCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, err := deps.Run(
		runCtx,
		"ffmpeg",
		"-hide_banner",
		"-loglevel", "error",
		"-f", "lavfi",
		"-i", "color=c=black:s=640x360:d=0.1",
		"-frames:v", "1",
		"-c:v", candidate,
		"-f", "null",
		"-",
	)
	if err != nil {
		return "libx264"
	}
	return candidate
}

func firstNonEmptyLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func formatErr(err error, out string) string {
	if line := firstNonEmptyLine(out); line != "" {
		return line
	}
	return err.Error()
}
