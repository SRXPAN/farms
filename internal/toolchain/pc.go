package toolchain

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// The smallest PC the local path was tried on (docs/specs/distribution.md).
const (
	MinThreads    = 4
	MinRAM        = 8 << 30
	MinWindows    = 19045
	MinFreeBytes  = 20 << 30
	encoderProbe  = 45 * time.Second // the first call of a graphics driver is slow
	encoderFrames = 30
)

// GPU is one graphics card as Windows knows it.
type GPU struct {
	Name   string `json:"name"`
	Driver string `json:"driver"`
	VRAM   uint64 `json:"vram_bytes"`
}

// PC is what the farm has to work with.
type PC struct {
	Windows string `json:"windows"`
	Build   int    `json:"build"`
	Arch    string `json:"arch"`
	CPU     string `json:"cpu"`
	Threads int    `json:"threads"`
	RAM     uint64 `json:"ram_bytes"`
	GPUs    []GPU  `json:"gpus"`
	Free    uint64 `json:"free_bytes"`
}

// PCRow is one line of the report: a fact, and whether it is enough.
type PCRow struct {
	Key   string `json:"key"`
	Title string `json:"title"`
	Value string `json:"value"`
	Level string `json:"level"` // ok | warn | bad
	Note  string `json:"note,omitempty"`
}

// ReadPC asks Windows about the computer. free is the space on the disk of the farm.
func ReadPC(free uint64) PC {
	pc := PC{Arch: runtime.GOARCH, Threads: runtime.NumCPU(), Free: free, GPUs: []GPU{}}
	fillPC(&pc)
	return pc
}

// Judge compares the computer with the smallest one the local path works on. A weak PC is told about, not refused.
func (pc PC) Judge() []PCRow {
	level := func(ok bool) string {
		if ok {
			return "ok"
		}
		return "warn"
	}
	gb := func(n uint64) string {
		return strings.Replace(fmt.Sprintf("%.1f ГБ", float64(n)/(1<<30)), ".", ",", 1)
	}
	system := PCRow{Key: "system", Title: "Система", Value: strings.TrimSpace(fmt.Sprintf("%s, збірка %d", pc.Windows, pc.Build)), Level: level(pc.Build >= MinWindows)}
	if pc.Arch != "amd64" {
		system.Level, system.Note = "bad", "Потрібна Windows x64"
	} else if system.Level != "ok" {
		system.Note = "Перевірено на Windows 10 22H2 і новіших"
	}
	cpu := PCRow{Key: "cpu", Title: "Процесор", Value: fmt.Sprintf("%s, потоків: %d", pc.CPU, pc.Threads), Level: level(pc.Threads >= MinThreads)}
	if cpu.Level != "ok" {
		cpu.Note = fmt.Sprintf("Менше за %d потоки: монтаж триватиме довго", MinThreads)
	}
	// Windows keeps a part of the memory for the hardware, 8 GB on the box are less here.
	ram := PCRow{Key: "ram", Title: "Пам’ять", Value: gb(pc.RAM), Level: level(pc.RAM >= MinRAM*9/10)}
	if ram.Level != "ok" {
		ram.Note = "Рекомендовано 8 ГБ: закривайте інші програми під час монтажу"
	}
	disk := PCRow{Key: "disk", Title: "Вільне місце", Value: gb(pc.Free), Level: level(pc.Free >= MinFreeBytes)}
	if disk.Level != "ok" {
		disk.Note = "Для роботи потрібно 20 ГБ: ферма зупиняє монтаж, коли місця мало"
	}
	gpu := PCRow{Key: "gpu", Title: "Відеокарта", Value: "Не знайдено", Level: "ok", Note: "Не обов’язкова: монтує процесор"}
	if len(pc.GPUs) > 0 {
		names := make([]string, len(pc.GPUs))
		for i, g := range pc.GPUs {
			names[i] = g.Name
			if g.VRAM > 0 {
				names[i] += ", " + gb(g.VRAM)
			}
		}
		gpu.Value, gpu.Note = strings.Join(names, "; "), ""
	}
	return []PCRow{system, cpu, ram, disk, gpu}
}

// EncoderTrial is a short real encoding with one encoder.
type EncoderTrial struct {
	Encoder string `json:"encoder"`
	OK      bool   `json:"ok"`
	MS      int64  `json:"ms"`
	Reason  string `json:"reason,omitempty"`
}

// TryEncoders makes a second of 1080×1920 video with the encoder of every graphics card and with the processor, then
// plays it back. A name in the list of FFmpeg proves nothing: a driver may be missing or refuse the size.
func TryEncoders(ctx context.Context, gpus []GPU, dir string, deps ProbeDeps) []EncoderTrial {
	deps = fillProbeDeps(deps)
	var names []string
	for _, g := range gpus {
		if _, encoder := classifyGPUVendor(g.Name); encoder != "" && !strings.Contains(strings.Join(names, " "), encoder) {
			names = append(names, encoder)
		}
	}
	names = append(names, "libx264")
	out := make([]EncoderTrial, 0, len(names))
	for _, name := range names {
		out = append(out, tryEncoder(ctx, name, dir, deps))
	}
	return out
}

func tryEncoder(ctx context.Context, name, dir string, deps ProbeDeps) EncoderTrial {
	trial := EncoderTrial{Encoder: name}
	if _, err := deps.LookPath("ffmpeg"); err != nil {
		trial.Reason = "FFmpeg ще не встановлено"
		return trial
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		trial.Reason = err.Error()
		return trial
	}
	file := filepath.Join(dir, "encoder_"+name+".mp4")
	defer os.Remove(file)
	ctx, cancel := context.WithTimeout(ctx, encoderProbe)
	defer cancel()
	began := time.Now()
	out, err := deps.Run(ctx, "ffmpeg", "-hide_banner", "-loglevel", "error", "-y", "-f", "lavfi", "-i", "testsrc2=s=1080x1920:r=30:d=1",
		"-frames:v", fmt.Sprint(encoderFrames), "-pix_fmt", "yuv420p", "-c:v", name, file)
	trial.MS = time.Since(began).Milliseconds()
	if err != nil {
		trial.Reason = encoderReason(ctx, out, err)
		return trial
	}
	out, err = deps.Run(ctx, "ffprobe", "-v", "error", "-count_frames", "-select_streams", "v:0", "-show_entries", "stream=nb_read_frames,width,height", "-of", "csv=p=0", file)
	if want := fmt.Sprintf("1080,1920,%d", encoderFrames); err != nil || strings.TrimRight(strings.TrimSpace(out), ",") != want {
		trial.Reason = "файл закодовано, але він не відтворюється"
		return trial
	}
	trial.OK = true
	return trial
}

func encoderReason(ctx context.Context, out string, err error) string {
	if ctx.Err() != nil {
		return "кодер не відповів вчасно"
	}
	text := strings.ToLower(out)
	switch {
	case strings.Contains(text, "amfrt") || strings.Contains(text, "nvenc") && strings.Contains(text, "cannot load") || strings.Contains(text, "mfx") || strings.Contains(text, "nvcuda"):
		return "немає драйвера відеокарти для кодування"
	case strings.Contains(text, "unknown encoder"):
		return "цього кодера немає у FFmpeg"
	}
	return "відеокарта не прийняла пробне відео: " + formatErr(err, out)
}
