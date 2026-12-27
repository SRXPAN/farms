package pipeline

import (
	"context"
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
		for _, file := range stills(e.Root, sh) {
			images, owner = append(images, file), append(owner, j)
		}
	}
	if len(texts) == 0 || len(images) == 0 || len(pool) < 2 {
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
