package pipeline

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"farms/internal/db"
)

const (
	// matchGain is the smallest similarity gain worth overruling the script model. On real stories
	// near-ties differ by up to 0.022 and plainly better shots by 0.07 and more.
	matchGain       = 0.03
	matchShortShot  = 0.01 // per second a shot is too short for its scene
	matchMsPerWord  = 400
	shotMatchBudget = 2 * time.Minute
)

// matchShots looks at the pictures: the script model chose shots by their tags only. A shot changes when
// another one shows the scene clearly better. Any problem leaves the choice of the script model.
func (e *Engine) matchShots(ctx context.Context, brandID, lang string, sb *topicStoryboard, pool []db.TopicShot, pinned bool) int {
	var texts, images []string
	var scenes, owner []int // owner: the shot of each image
	for i, sc := range sb.Scenes {
		text := strings.TrimSpace(sc.Visual)
		if text == "" && strings.EqualFold(lang, "en") {
			text = strings.TrimSpace(sc.Narration)
		}
		if text != "" && (i > 0 || !pinned) {
			texts, scenes = append(texts, text), append(scenes, i)
		}
	}
	for j, sh := range pool {
		if sh.ThumbPath == "" {
			return 0
		}
		p := sh.ThumbPath
		if !filepath.IsAbs(p) {
			p = filepath.Join(e.Root, p)
		}
		images, owner = append(images, p), append(owner, j)
		// One frame hides a title card or a cut later in the shot.
		stem := strings.TrimSuffix(p, filepath.Ext(p))
		for _, more := range []string{stem + ".first.jpg", stem + ".last.jpg"} {
			if st, err := os.Stat(more); err == nil && st.Mode().IsRegular() {
				images, owner = append(images, more), append(owner, j)
			}
		}
	}
	if len(texts) == 0 || len(pool) < 2 {
		return 0
	}
	table, err := e.pictureScores(ctx, brandID, texts, images)
	if err != nil {
		if e.Logger != nil && ctx.Err() == nil {
			e.Logger.Info("добір кадрів за зображенням пропущено", "reason", err)
		}
		return 0
	}
	picks := make([]int, len(sb.Scenes))
	for i, sc := range sb.Scenes {
		picks[i] = sc.Shot - 1
	}
	rows := make([][]float64, len(sb.Scenes)) // nil: the scene keeps its shot
	for k, i := range scenes {
		row := weakestFrame(table[k], owner, len(pool))
		need := float64(len(spokenWords(sb.Scenes[i].Narration)) * matchMsPerWord)
		for j, sh := range pool {
			row[j] -= matchShortShot * max(0, need-float64(sh.DurationMs)) / 1000
		}
		rows[i] = row
	}
	changed := 0
	for i, shot := range improvePicks(picks, rows) {
		if sb.Scenes[i].Shot != shot+1 {
			sb.Scenes[i].Shot = shot + 1
			changed++
		}
	}
	return changed
}

// weakestFrame scores a shot by its worst sample: the viewer sees all of it.
func weakestFrame(scores []float64, owner []int, shots int) []float64 {
	row := make([]float64, shots)
	for j := range row {
		row[j] = 1
	}
	for n, score := range scores {
		row[owner[n]] = min(row[owner[n]], score)
	}
	return row
}

// improvePicks takes the best single replacement or swap until none is worth it. Shots never repeat.
func improvePicks(picks []int, rows [][]float64) []int {
	for range 4 * len(picks) {
		used := map[int]bool{}
		for _, p := range picks {
			used[p] = true
		}
		best, a, b, shot := matchGain, -1, -1, -1
		for i, row := range rows {
			if row == nil {
				continue
			}
			for j := range row {
				if gain := row[j] - row[picks[i]]; !used[j] && gain > best {
					best, a, b, shot = gain, i, -1, j
				}
			}
			for k := i + 1; k < len(rows); k++ {
				if rows[k] == nil {
					continue
				}
				if gain := row[picks[k]] + rows[k][picks[i]] - row[picks[i]] - rows[k][picks[k]]; gain > best {
					best, a, b = gain, i, k
				}
			}
		}
		switch {
		case a < 0:
			return picks
		case b >= 0:
			picks[a], picks[b] = picks[b], picks[a]
		default:
			picks[a] = shot
		}
	}
	return picks
}

func (e *Engine) pictureScores(ctx context.Context, brandID string, texts, images []string) ([][]float64, error) {
	ctx, cancel := context.WithTimeout(ctx, shotMatchBudget)
	defer cancel()
	data, err := e.runTextAdapter(ctx, "semantic_embed", brandID+"\nshots\n"+strings.Join(texts, "\n")+strings.Join(images, "\n"), &brandID,
		map[string]any{"texts": texts, "images": images, "models_dir": filepath.Join(e.Root, "tools", "models", "clip")})
	if err != nil {
		return nil, err
	}
	if skipped, _ := data["skipped"].(bool); skipped {
		return nil, errors.New("модель недоступна: " + strVal(data, "reason"))
	}
	bad := errors.New("неочікувана відповідь моделі зображень")
	rows, _ := data["scores"].([]any)
	if len(rows) != len(texts) {
		return nil, bad
	}
	out := make([][]float64, len(rows))
	for i, r := range rows {
		nums, _ := r.([]any)
		if len(nums) != len(images) {
			return nil, bad
		}
		out[i] = make([]float64, len(nums))
		for j, n := range nums {
			f, ok := n.(float64)
			if !ok {
				return nil, bad
			}
			out[i][j] = f
		}
	}
	return out, nil
}
