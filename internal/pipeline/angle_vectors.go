package pipeline

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"farms/internal/db"
)

const (
	// SemanticModelID and SemanticModelVersion identify comparable vectors; others are ignored.
	SemanticModelID      = "sentence-transformers/paraphrase-multilingual-MiniLM-L12-v2"
	SemanticModelVersion = "1"
	semanticDims         = 384
	semanticBackfill     = 64 // older angles embedded per adapter start
	semanticTimeout      = time.Minute
	// balancedSemanticThreshold only stops near-copies: that mode allows a related subject.
	balancedSemanticThreshold = 0.90
)

// angleVectors compares new angles of one topic with the used ones by meaning. An adapter start costs
// about two seconds, almost all of it loading the model, so the candidate and the angles that still have
// no vector go in one call, and only after the free checks have accepted the script. Without the adapter
// or the model it switches itself off and the lexical rule stays the only one.
type angleVectors struct {
	e       *Engine
	topic   db.Topic
	used    []db.TopicAngle
	vecs    map[string][]float32 // by angle ID
	missing []db.TopicAngle
	seen    map[string][]float32 // by text, across self-corrections
	off     bool
}

func (e *Engine) newAngleVectors(t db.Topic) *angleVectors {
	return &angleVectors{e: e, topic: t, seen: map[string][]float32{}}
}

func angleText(title, hook string) string {
	return strings.TrimSpace(strings.Join(strings.Fields(title), " ") + "\n" + strings.Join(strings.Fields(hook), " "))
}

// AngleTextHash identifies the text an angle vector was made from.
func AngleTextHash(title, hook string) string {
	sum := sha256.Sum256([]byte(angleText(title, hook)))
	return hex.EncodeToString(sum[:])
}

// load reads the stored vectors of the used angles; a missing or outdated one is queued for backfill.
func (a *angleVectors) load(ctx context.Context, used []db.TopicAngle) {
	a.used, a.missing, a.vecs = used, nil, map[string][]float32{}
	if a.off || len(used) == 0 {
		return
	}
	stored, err := AngleVectors(ctx, a.e.Store, a.topic.BrandID, used)
	if err != nil {
		a.disable(err)
		return
	}
	a.vecs = stored
	for i := len(used) - 1; i >= 0 && len(a.missing) < semanticBackfill; i-- { // newest first
		if _, ok := stored[used[i].ID]; !ok {
			a.missing = append(a.missing, used[i])
		}
	}
}

// AngleVectors returns the current vectors of the given angles by angle ID. Vectors of another model,
// another version or an older text are left out.
func AngleVectors(ctx context.Context, store *db.Store, brandID string, angles []db.TopicAngle) (map[string][]float32, error) {
	hashes := make(map[string]string, len(angles))
	for _, u := range angles {
		hashes[u.ID] = AngleTextHash(u.AngleTitle, u.HookSummary)
	}
	rows, err := store.ListSemanticEmbeddings(ctx, brandID, "angle", SemanticModelID)
	if err != nil {
		return nil, err
	}
	out := map[string][]float32{}
	for _, v := range rows {
		if v.ModelVersion == SemanticModelVersion && hashes[v.EntityID] == v.TextHash {
			out[v.EntityID] = v.Vector
		}
	}
	return out, nil
}

// check rejects a paraphrase of a used angle. Replicas of hits never come through here.
func (a *angleVectors) check(ctx context.Context, mode, title, hook string) error {
	threshold := DefaultSemanticThreshold
	switch mode {
	case "free":
		return nil
	case "balanced":
		threshold = balancedSemanticThreshold
	}
	if a.off || len(a.used) == 0 {
		return nil
	}
	vec := a.vector(ctx, title, hook)
	if vec == nil {
		return nil
	}
	m := FindNearestAngle(title, hook, a.used, vec, a.vecs, SemanticOpts{Threshold: threshold})
	if m != nil && m.Blocked && m.Method == "semantic" && m.Similarity >= threshold {
		return fmt.Errorf("кут %q переказує вже використаний %q (схожість %d%%) — оберіть інший", title, m.Title, m.SimilarityPct())
	}
	return nil
}

// remember stores the vector of the angle a new variant has just taken.
func (a *angleVectors) remember(ctx context.Context, variantID string) {
	if a.off {
		return
	}
	angles, err := a.e.Store.ListTopicAngles(ctx, a.topic.ID)
	if err != nil {
		return
	}
	for _, u := range angles {
		if u.VariantID != variantID {
			continue
		}
		if vec := a.vector(ctx, u.AngleTitle, u.HookSummary); vec != nil {
			a.store(ctx, u, vec)
		}
	}
}

func (a *angleVectors) vector(ctx context.Context, title, hook string) []float32 {
	text := angleText(title, hook)
	if vec, ok := a.seen[text]; ok {
		return vec
	}
	texts := []string{text}
	for _, u := range a.missing {
		texts = append(texts, angleText(u.AngleTitle, u.HookSummary))
	}
	vecs, err := a.e.embedTexts(ctx, a.topic.BrandID, texts)
	if err != nil {
		if ctx.Err() == nil {
			a.disable(err)
		}
		return nil
	}
	for i, u := range a.missing {
		a.vecs[u.ID] = vecs[i+1]
		a.store(ctx, u, vecs[i+1])
	}
	a.missing = nil
	a.seen[text] = vecs[0]
	return vecs[0]
}

func (a *angleVectors) store(ctx context.Context, u db.TopicAngle, vec []float32) {
	err := a.e.Store.UpsertSemanticEmbedding(ctx, db.SemanticVector{EntityType: "angle", EntityID: u.ID, BrandID: a.topic.BrandID,
		Language: a.topic.Language, TextHash: AngleTextHash(u.AngleTitle, u.HookSummary), ModelID: SemanticModelID,
		ModelVersion: SemanticModelVersion, Vector: vec}, a.e.now())
	if err != nil && a.e.Logger != nil {
		a.e.Logger.Warn("вектор кута не збережено", "angle_id", u.ID, "err", err)
	}
}

func (a *angleVectors) disable(err error) {
	a.off = true
	if a.e.Logger != nil {
		a.e.Logger.Info("семантична перевірка кутів вимкнена, діє лексична", "reason", err)
	}
}

// embedTexts returns one vector per text from the local CPU model, never downloading it.
func (e *Engine) embedTexts(ctx context.Context, brandID string, texts []string) ([][]float32, error) {
	ctx, cancel := context.WithTimeout(ctx, semanticTimeout)
	defer cancel()
	data, err := e.runTextAdapter(ctx, "semantic_embed", brandID+"\n"+strings.Join(texts, "\n"), &brandID, map[string]any{
		"texts": texts, "model_id": SemanticModelID, "local_files_only": true,
		"cache_dir": filepath.Join(e.Root, "tools", "models", "fastembed"),
	})
	if err != nil {
		return nil, err
	}
	if skipped, _ := data["skipped"].(bool); skipped {
		return nil, errors.New("модель недоступна: " + strVal(data, "reason"))
	}
	rows, _ := data["vectors"].([]any)
	if strVal(data, "model_id") != SemanticModelID || strVal(data, "model_version") != SemanticModelVersion || len(rows) != len(texts) {
		return nil, errors.New("неочікувана відповідь моделі векторів")
	}
	out := make([][]float32, len(rows))
	for i, row := range rows {
		nums, _ := row.([]any)
		if len(nums) != semanticDims {
			return nil, fmt.Errorf("розмірність вектора %d, очікувалось %d", len(nums), semanticDims)
		}
		out[i] = make([]float32, len(nums))
		for k, n := range nums {
			f, ok := n.(float64)
			if !ok {
				return nil, errors.New("нечислове значення у векторі")
			}
			out[i][k] = float32(f)
		}
	}
	return out, nil
}
