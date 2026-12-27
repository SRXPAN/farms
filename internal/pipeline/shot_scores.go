package pipeline

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"

	"farms/internal/db"
	"farms/internal/direction"
	"farms/internal/llm"
)

// stills lists the frames of a shot that exist on the disk: the middle one, then the first and the last.
// One frame hides a title card, a cut or a webcam later in the shot.
func stills(root string, sh db.TopicShot) []string {
	if sh.ThumbPath == "" {
		return nil
	}
	p := sh.ThumbPath
	if !filepath.IsAbs(p) {
		p = filepath.Join(root, p)
	}
	stem := strings.TrimSuffix(p, filepath.Ext(p))
	var out []string
	for _, name := range []string{p, stem + ".first.jpg", stem + ".last.jpg"} {
		if st, err := os.Stat(name); err == nil && st.Mode().IsRegular() {
			out = append(out, name)
		}
	}
	return out
}

// weakestFrame scores a shot by its worst sample: the viewer sees all of it. Frames that could not be read
// are left out, and a shot without a single readable one stays unknown.
func weakestFrame(scores []float64, owner []int, shots int) []float64 {
	row := make([]float64, shots)
	for j := range row {
		row[j] = direction.Unknown
	}
	for n, score := range scores {
		if at := &row[owner[n]]; !math.IsNaN(score) && (math.IsNaN(*at) || score < *at) {
			*at = score
		}
	}
	return row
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
			if !ok && n != nil {
				return nil, bad
			}
			if n == nil {
				f = direction.Unknown
			}
			out[i][j] = f
		}
	}
	return out, nil
}

// scoreBook keeps the measured pairs of a topic, so the studio can explain a choice without the model.
type scoreBook struct {
	path string
	Seen map[string]float64 `json:"scores"`
}

const maxScores = 20000

func openScores(root, topicID string) *scoreBook {
	b := &scoreBook{path: filepath.Join(root, "data", "cache", db.TopicSourceID(topicID), "match.json")}
	if raw, err := os.ReadFile(b.path); err != nil || json.Unmarshal(raw, b) != nil || len(b.Seen) > maxScores {
		b.Seen = nil
	}
	if b.Seen == nil {
		b.Seen = map[string]float64{}
	}
	return b
}

func scoreKey(text, shot string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:8]) + ":" + shot
}

func (b *scoreBook) of(text, shot string) float64 {
	if v, ok := b.Seen[scoreKey(text, shot)]; ok {
		return v
	}
	return direction.Unknown
}

// measure compares the pairs nobody has compared yet. Without the model the scores stay unknown and the
// tags decide.
func (b *scoreBook) measure(ctx context.Context, e *Engine, brandID string, texts []string, shots []db.TopicShot) error {
	fresh := func(text, shot string) bool { _, ok := b.Seen[scoreKey(text, shot)]; return !ok }
	var ask, images []string
	var pool []db.TopicShot
	var owner []int
	asked := map[string]bool{}
	for _, sh := range shots {
		var files []string
		for _, text := range texts {
			if text == "" || !fresh(text, sh.ID) {
				continue
			}
			if files == nil {
				if files = stills(e.Root, sh); len(files) == 0 {
					break
				}
			}
			if !asked[text] {
				asked[text], ask = true, append(ask, text)
			}
		}
		for _, f := range files {
			images, owner = append(images, f), append(owner, len(pool))
		}
		if len(files) > 0 {
			pool = append(pool, sh)
		}
	}
	if len(images) == 0 || len(ask) == 0 {
		return nil
	}
	table, err := e.pictureScores(ctx, brandID, ask, images)
	if err != nil {
		return err
	}
	for i, text := range ask {
		for j, score := range weakestFrame(table[i], owner, len(pool)) {
			if !math.IsNaN(score) {
				b.Seen[scoreKey(text, pool[j].ID)] = score
			}
		}
	}
	raw, err := json.Marshal(b)
	if err == nil {
		_ = llm.WriteAtomic(b.path, raw) // only a cache
	}
	return nil
}
