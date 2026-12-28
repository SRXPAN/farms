package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/orchestrator"
	"farms/internal/runner"
	"farms/internal/staging"
	"farms/internal/verdict"
)

// sceneLayout is where the renderer has put the drawn things of one scene. The check of the finished file needs
// it, the passport does not.
type sceneLayout struct {
	Scene   int     `json:"scene"`
	Graphic []int   `json:"graphic_box,omitempty"`
	Boxes   [][]int `json:"boxes,omitempty"`
	Floor   [][]int `json:"floor,omitempty"`
}

func layoutOf(data map[string]any) (out []sceneLayout) {
	raw, err := json.Marshal(data["stage"])
	if err == nil {
		_ = json.Unmarshal(raw, &out)
	}
	return out
}

// fileCut is one planned part of the film as the renderer checks it.
type fileCut struct {
	sceneLayout
	First    int64            `json:"first"`
	End      int64            `json:"end"`
	Show     string           `json:"show"`
	Emotion  string           `json:"emotion"`
	Picture  *staging.Graphic `json:"graphic,omitempty"`
	ShotPath string           `json:"shot_path,omitempty"`
}

type fileLook struct {
	Scene int     `json:"scene"`
	At    int64   `json:"at_ms"`
	What  string  `json:"what"`  // end, words, host, card, scene or shot
	State string  `json:"state"` // ok, bad or unknown
	Value float64 `json:"value"`
}

type fileLine struct {
	Line  int     `json:"line"`
	Scene int     `json:"scene"`
	At    int64   `json:"at_ms"`
	State string  `json:"state"`
	Value float64 `json:"value"`
}

// fileReport is what was measured in the finished MP4.
type fileReport struct {
	Looks  []fileLook `json:"looks"`
	Lines  []fileLine `json:"lines"`
	Jumps  []int64    `json:"jumps"`
	Frames int        `json:"frames"`
}

var errOldLayout = errors.New("ролик змонтовано до появи звірки, перемонтуйте його")

// fileCuts joins the plan of the script with the frames of the montage. graphics are the cards proven again from
// the evidence, so a card changed on its way to the picture is found.
func fileCuts(sb topicStoryboard, m renderManifest, graphics map[int]*staging.Graphic, paths map[string]string) ([]fileCut, error) {
	placed := map[int]sceneLayout{}
	for _, l := range m.Layout {
		placed[l.Scene] = l
	}
	var out []fileCut
	for _, c := range m.Cuts {
		n := max(1, c.Scene)
		if n > len(sb.Scenes) {
			return nil, errors.New("монтаж не збігається зі сценарієм")
		}
		cut := fileCut{sceneLayout: sceneLayout{Scene: n}, First: c.First, End: c.Limit, Show: staging.Shot, ShotPath: paths[c.Shot]}
		if show := sb.Scenes[n-1].Show; show != nil {
			l, known := placed[n]
			if !known {
				return nil, errOldLayout
			}
			cut.sceneLayout, cut.Show, cut.Emotion = l, show.Type, show.Emotion
			if show.Type == staging.Scheme {
				cut.Picture = graphics[n]
			}
			if last := len(out) - 1; !show.NeedsShot() && last >= 0 && out[last].Scene == n {
				out[last].End = cut.End
				continue
			}
		}
		out = append(out, cut)
	}
	if len(out) == 0 {
		return nil, errors.New("у монтажі немає сцен")
	}
	return out, nil
}

// inspectFile lets the renderer compare the finished film with its plan. No model is asked and nothing is written.
func (e *Engine) inspectFile(ctx context.Context, v db.Variant, m renderManifest, cuts []fileCut, voice string) (fileReport, error) {
	var out fileReport
	dir := filepath.Join(e.Root, "adapters", "renderer", "ffmpeg_stable_ts")
	manifest, err := runner.LoadManifest(filepath.Join(dir, "adapter.json"))
	if err != nil {
		return out, err
	}
	lines := []map[string]any{}
	if m.Speech != nil {
		for _, l := range m.Speech.Lines {
			lines = append(lines, map[string]any{"scene": l.Scene, "start_ms": l.StartMs, "end_ms": l.EndMs})
		}
	}
	work := filepath.Dir(*v.VideoPath)
	res, err := e.Runner.Execute(ctx, runner.Call{Manifest: manifest, AdapterDir: dir, Locks: []orchestrator.LockKey{orchestrator.CPURenderLock()},
		Request: models.AdapterRequest{JobID: "final_" + v.ID, Stage: models.StageRenderer, SchemaVersion: "1.1", Workdir: work, BrandID: &v.BrandID,
			Payload: map[string]any{"mode": "final_check", "video_path": *v.VideoPath, "subs_path": filepath.Join(work, "subs.ass"), "audio_path": voice,
				"project_root": e.Root, "overlays_ms": m.OverlaysMS, "cuts": cuts, "lines": lines}}})
	if err != nil {
		return out, err
	}
	raw, err := json.Marshal(res.Result.Data)
	if err != nil {
		return out, err
	}
	if err = json.Unmarshal(raw, &out); err == nil && len(out.Looks) == 0 {
		err = errors.New("звірка нічого не переглянула")
	}
	return out, err
}

func voiceFile(video string) string {
	for _, name := range []string{"narration.wav", "narration.mp3"} {
		if p := filepath.Join(filepath.Dir(video), name); isFile(p) {
			return p
		}
	}
	return ""
}

// forgetDrawings removes the drawn parts kept for a cheap repeat, so a repair draws them again. The recordings of
// the voice stay.
func forgetDrawings(video string) error {
	dir := filepath.Dir(video)
	if video == "" || !models.IsValidSafeID(filepath.Base(dir)) {
		return nil
	}
	return os.RemoveAll(filepath.Join(dir, "stage"))
}

// fileFindings translates the measurements. A scene needs one clear look: a doubtful frame beside a clear one is
// nothing, a scene without any clear frame stays unknown.
func fileFindings(r fileReport, must map[int]bool) (out []verdict.Finding) {
	add := func(level, criterion, code string, scene int, at int64, action, why, fix string) {
		out = append(out, verdict.Finding{Code: code, Criterion: criterion, Level: level, Scene: scene, At: at, Why: why, Fix: fix, By: "file", Action: action})
	}
	bad := map[[2]any]bool{}
	at := map[[2]int64]map[string]bool{}
	for _, l := range r.Looks {
		if l.State == "bad" {
			key := [2]int64{int64(l.Scene), l.At}
			if at[key] == nil {
				at[key] = map[string]bool{}
			}
			at[key][l.What] = true
		}
	}
	clear, seen := map[int]bool{}, map[int]int64{}
	for _, l := range r.Looks {
		if l.What == "scene" || l.What == "shot" {
			if _, known := seen[l.Scene]; !known {
				seen[l.Scene] = l.At
			}
			clear[l.Scene] = clear[l.Scene] || l.State != "unknown"
		}
		if l.State != "bad" || bad[[2]any{l.Scene, l.What}] {
			continue
		}
		bad[[2]any{l.Scene, l.What}] = true
		switch l.What {
		case "end":
			add(verdict.Block, verdict.Layout, "extra_tail", l.Scene, l.At, verdict.Recompose, "Після останньої сцени йде зайва картинка", "Змонтуй ролик ще раз")
		case "card":
			if !at[[2]int64{int64(l.Scene), l.At}]["scene"] { // a foreign picture over everything is said once
				add(verdict.Block, verdict.Facts, "card", l.Scene, l.At, verdict.Redraw, "Графіка в ролику відрізняється від перевірених даних", "Намалюй графіку цієї сцени ще раз")
			}
		case "scene":
			add(verdict.Block, verdict.Shots, "foreign", l.Scene, l.At, verdict.Recompose, "У сцені є картинка, якої немає в плані", "Змонтуй сцену ще раз")
		case "shot":
			if l.Value < 0 {
				add(verdict.Block, verdict.Shots, "foreign", l.Scene, l.At, verdict.Recompose, "Поверх кадру лежить чужа картинка", "Змонтуй сцену ще раз")
			} else {
				add(verdict.Block, verdict.Shots, "other_shot", l.Scene, l.At, verdict.Recompose, "У сцені не той кадр, що вибрано", "Змонтуй сцену ще раз")
			}
		case "host":
			level := verdict.Must
			if must[l.Scene] {
				level = verdict.Block
			}
			add(level, verdict.Layout, "host_lost", l.Scene, l.At, verdict.Redraw, "Ведучого не видно там, де він має бути", "Намалюй ведучого ще раз")
		case "blink":
			add(verdict.Must, verdict.Layout, "host_blinks", l.Scene, l.At, verdict.Recompose, "Ведучий блимає на стику сцен", "Змонтуй ролик ще раз")
		case "words":
			add(verdict.Must, verdict.Captions, "covered_words", l.Scene, l.At, verdict.Recompose, "Субтитри закрито іншою картинкою", "Змонтуй сцену ще раз")
		}
	}
	for _, scene := range sortedKeys(seen) {
		if !clear[scene] {
			add(verdict.Unknown, verdict.Shots, "unseen", scene, seen[scene], "", "Кадр цієї сцени не вдалося звірити з джерелом", "Переглянь сцену самостійно")
		}
	}
	for _, l := range r.Lines {
		if l.State == "bad" {
			add(verdict.Block, verdict.Voice, "lost_line", l.Scene, l.At, verdict.Recompose, fmt.Sprintf("Репліки %d не чути у готовому файлі", l.Line), "Змонтуй звук ще раз")
		} else if l.State == "noisy" {
			add(verdict.Must, verdict.Voice, "drowned_line", l.Scene, l.At, verdict.Recompose, fmt.Sprintf("Репліку %d заглушує інший звук", l.Line), "Змонтуй звук ще раз або стиш музику")
		} else if l.State == "unknown" {
			add(verdict.Unknown, verdict.Voice, "unheard", l.Scene, l.At, "", fmt.Sprintf("Репліку %d не вдалося знайти в озвучці", l.Line), "Прослухай це місце")
		}
	}
	return out
}
