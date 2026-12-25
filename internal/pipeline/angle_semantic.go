package pipeline

import (
	"math"

	"farms/internal/db"
)

// DefaultSemanticThreshold is the cosine similarity threshold for flagging paraphrase duplicates.
const DefaultSemanticThreshold = 0.78

// SemanticOpts configures FindNearestAngle matching and winner-replication bypass.
type SemanticOpts struct {
	Threshold        float64
	AllowReplication bool
}

// NearestTopicMatch describes the closest previously used angle or topic.
type NearestTopicMatch struct {
	TopicID    string  `json:"topic_id"`
	Title      string  `json:"title"`
	Similarity float64 `json:"similarity"`
	Method     string  `json:"method"` // "semantic" | "lexical"
	Duplicate  bool    `json:"duplicate"`
	Blocked    bool    `json:"blocked"`
}

// SimilarityPct returns Similarity rounded and clamped to [0, 100].
func (m *NearestTopicMatch) SimilarityPct() int {
	if m == nil {
		return 0
	}
	pct := int(math.Round(m.Similarity * 100))
	if pct < 0 {
		return 0
	}
	if pct > 100 {
		return 100
	}
	return pct
}

func lookupAngleVec(a db.TopicAngle, usedVecs map[string][]float32) ([]float32, bool) {
	if len(usedVecs) == 0 {
		return nil, false
	}
	if a.ID != "" {
		if v, ok := usedVecs[a.ID]; ok && len(v) > 0 {
			return v, true
		}
	}
	if a.TopicID != "" {
		if v, ok := usedVecs[a.TopicID]; ok && len(v) > 0 {
			return v, true
		}
	}
	return nil, false
}

// FindNearestAngle compares a candidate angle against previously used angles using
// FastEmbed cosine similarity when vectors are supplied, always keeping Dice/Jaccard
// lexical matching from angle_memory.go as active fallback.
// When opts.AllowReplication is true, matches are surfaced for display but never blocked.
func FindNearestAngle(
	candTitle, candHook string,
	used []db.TopicAngle,
	candVec []float32,
	usedVecs map[string][]float32,
	opts SemanticOpts,
) *NearestTopicMatch {
	if len(used) == 0 {
		return nil
	}
	threshold := opts.Threshold
	if threshold <= 0 {
		threshold = DefaultSemanticThreshold
	}

	var bestSem *NearestTopicMatch
	var bestLex *NearestTopicMatch
	for _, u := range used {
		lexScore := angleLexicalScore(u, candTitle, candHook)
		lexDup := isDuplicateAngle(u, candTitle, candHook)
		if lexScore > 0 || lexDup {
			cand := &NearestTopicMatch{
				TopicID:    u.TopicID,
				Title:      u.AngleTitle,
				Similarity: lexScore,
				Method:     "lexical",
				Duplicate:  lexDup,
			}
			if bestLex == nil || (cand.Duplicate && !bestLex.Duplicate) ||
				(cand.Duplicate == bestLex.Duplicate && cand.Similarity > bestLex.Similarity) {
				bestLex = cand
			}
		}

		if len(candVec) > 0 {
			if uv, ok := lookupAngleVec(u, usedVecs); ok && len(uv) == len(candVec) {
				sim := db.CosineSimilarity(candVec, uv)
				dup := sim >= threshold || lexDup
				if bestSem == nil || sim > bestSem.Similarity {
					bestSem = &NearestTopicMatch{
						TopicID:    u.TopicID,
						Title:      u.AngleTitle,
						Similarity: sim,
						Method:     "semantic",
						Duplicate:  dup,
					}
				}
			}
		}
	}

	var chosen *NearestTopicMatch
	switch {
	case bestSem != nil && bestSem.Similarity >= threshold:
		chosen = bestSem
	case bestLex != nil && bestLex.Duplicate:
		chosen = bestLex
	case bestSem != nil && (bestLex == nil || bestSem.Similarity >= bestLex.Similarity):
		chosen = bestSem
	case bestLex != nil:
		chosen = bestLex
	default:
		return nil
	}

	if opts.AllowReplication {
		chosen.Blocked = false
	} else {
		chosen.Blocked = chosen.Duplicate
	}
	return chosen
}
