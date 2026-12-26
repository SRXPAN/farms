package server

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"farms/internal/models"
	"farms/internal/toolchain"
)

func linkFile(t *testing.T, src, dst string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	if os.Link(src, dst) == nil {
		return
	}
	data, err := os.ReadFile(src)
	if err == nil {
		err = os.WriteFile(dst, data, 0o600)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// soakRoot assembles a farm of its own: copied adapter sources run by the installed Python
// environments, hard-linked tools and models, the stock config. The project itself is only read.
func soakRoot(t *testing.T, root string) toolchain.Layout {
	t.Helper()
	repo, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(filepath.Join(root, "config"), os.DirFS(filepath.Join(repo, "config"))); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"ingestion/article_extract", "ingestion/semantic_embed", "ingestion/footage_scout",
		"ingestion/yt_dlp", "ingestion/faster_whisper", "mutator/tts", "renderer/ffmpeg_stable_ts"} {
		src, dst := filepath.Join(repo, "adapters", rel), filepath.Join(root, "adapters", rel)
		python := filepath.Join(src, ".venv", "Scripts", "python.exe")
		if _, err := os.Stat(python); err != nil {
			t.Skipf("adapter %s is not installed", rel)
		}
		err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			name := d.Name()
			if d.IsDir() {
				if p != src && (strings.HasPrefix(name, ".") || name == "__pycache__" || name == "tests") {
					return filepath.SkipDir
				}
				return nil
			}
			if ext := filepath.Ext(name); ext != ".py" && ext != ".json" {
				return nil
			}
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			if name == "adapter.json" {
				var m models.AdapterManifest
				if err := json.Unmarshal(data, &m); err != nil {
					return err
				}
				m.Runtime, m.EntryCommand = models.RuntimeBinary, []string{python, "main.py"}
				if data, err = json.Marshal(m); err != nil {
					return err
				}
			}
			r, _ := filepath.Rel(src, p)
			target := filepath.Join(dst, r)
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			return os.WriteFile(target, data, 0o600)
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{"fastembed", "opencv", "piper", "silero", "kokoro", "clip"} {
		src := filepath.Join(repo, "tools", "models", dir)
		if _, err := os.Stat(src); err != nil {
			t.Skipf("model %s is not installed", dir)
		}
		_ = filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				t.Fatal(err)
			}
			if d.IsDir() {
				return nil
			}
			real, err := filepath.EvalSymlinks(p)
			if err != nil {
				t.Fatal(err)
			}
			r, _ := filepath.Rel(repo, p)
			linkFile(t, real, filepath.Join(root, r))
			return nil
		})
	}
	for _, tool := range []string{"ffmpeg.exe", "ffprobe.exe"} {
		linkFile(t, filepath.Join(repo, "tools", "ffmpeg", tool), filepath.Join(root, "tools", "ffmpeg", tool))
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	linkFile(t, exe, filepath.Join(root, "tools", "yt-dlp", soakFakeTool))
	return toolchain.Resolve(root)
}

// soakClips renders three 56 s source videos of ten visibly different moving scenes each.
func soakClips(t *testing.T, layout toolchain.Layout, root string) {
	t.Helper()
	ffmpeg, _, err := layout.LookPath("ffmpeg")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "tools", "yt-dlp", "clips")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for v := range 3 {
		args := []string{"-v", "error", "-threads", "2"}
		graph, labels := "", ""
		for s := range 14 {
			n := v*14 + s
			args = append(args, "-f", "lavfi", "-i", fmt.Sprintf("color=c=0x%02x%02x%02x:s=640x360:r=30:d=4", 40+n*53%160, 40+n*97%160, 40+n*31%160))
			graph += fmt.Sprintf("[%d:v]", s)
			boxes := 5
			if n == soakFrozenScene {
				boxes = 1 // almost flat: the camera motion of the montage cannot hide the freeze
			}
			for b := range boxes {
				k := n*7 + b*13
				graph += fmt.Sprintf("drawbox=x=%d:y=%d:w=%d:h=%d:c=0x%02x%02x%02x:t=fill,",
					k*61%520, k*37%260, 60+k*17%160, 40+k*23%120, k*71%256, k*41%256, k*113%256)
			}
			if n != soakFrozenScene {
				graph += fmt.Sprintf("scroll=h=%s:v=0.003,", []string{"0.006", "-0.006"}[n%2])
			}
			graph += fmt.Sprintf("format=yuv420p[s%d];", s)
			labels += fmt.Sprintf("[s%d]", s)
		}
		graph += labels + "concat=n=14:v=1:a=0[v]"
		args = append(args, "-filter_complex", graph, "-map", "[v]", "-c:v", "libx264", "-preset", "ultrafast", "-crf", "20",
			filepath.Join(dir, fmt.Sprintf("clip%d.mp4", v)))
		wg.Add(1)
		go func() {
			defer wg.Done()
			if out, err := exec.Command(ffmpeg, args...).CombinedOutput(); err != nil {
				t.Errorf("fixture: %v %.400s", err, out)
			}
		}()
	}
	wg.Wait()
	if t.Failed() {
		t.FailNow()
	}
}
