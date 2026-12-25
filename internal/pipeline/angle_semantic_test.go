package pipeline

import (
	"math"
	"testing"

	"farms/internal/db"
)

// makeUnitVec builds a 384-dim unit vector that has exact cosine similarity `sim`
// against basis vector e_0 (dimension 0 = 1, rest = 0).
func makeUnitVec(sim float64) []float32 {
	const dims = 384
	v := make([]float32, dims)
	if sim > 1 {
		sim = 1
	}
	if sim < -1 {
		sim = -1
	}
	v[0] = float32(sim)
	v[1] = float32(math.Sqrt(1 - sim*sim))
	return v
}

func TestFindNearestAngleMandatoryPairs(t *testing.T) {
	basis := makeUnitVec(1.0)

	t.Run("paraphrased_old_news_blocked", func(t *testing.T) {
		used := []db.TopicAngle{{
			ID:          "ang_1",
			TopicID:     "top_gta",
			AngleTitle:  "Секретна економіка нового оновлення",
			HookSummary: "Як патч повністю змінив ціни на ринку",
		}}
		vecs := map[string][]float32{"ang_1": makeUnitVec(0.86)}
		match := FindNearestAngle(
			"Нове оновлення зламало економічний баланс",
			"Чому гравці втрачають гроші після патчу",
			used,
			basis,
			vecs,
			SemanticOpts{AllowReplication: false},
		)
		if match == nil {
			t.Fatal("expected semantic match")
		}
		if match.Method != "semantic" || match.Similarity < DefaultSemanticThreshold {
			t.Fatalf("unexpected match: %+v", match)
		}
		if !match.Duplicate || !match.Blocked {
			t.Fatalf("paraphrased old news must be duplicate and blocked, got %+v", match)
		}
		if match.SimilarityPct() != 86 {
			t.Fatalf("SimilarityPct = %d, want 86", match.SimilarityPct())
		}
	})

	t.Run("same_game_new_event_allowed", func(t *testing.T) {
		used := []db.TopicAngle{{
			ID:          "ang_2",
			TopicID:     "top_gta",
			AngleTitle:  "Секретний гараж у північному районі",
			HookSummary: "Де знайти рідкісні авто без місії",
		}}
		vecs := map[string][]float32{"ang_2": makeUnitVec(0.42)}
		match := FindNearestAngle(
			"Зимовий турнір у цій самій грі",
			"Нова подія сезону відкриває ексклюзивні нагороди",
			used,
			basis,
			vecs,
			SemanticOpts{AllowReplication: false},
		)
		if match == nil {
			t.Fatal("expected nearest match metadata for display")
		}
		if match.Similarity >= DefaultSemanticThreshold {
			t.Fatalf("same game new event should be < 0.78, got %+v", match)
		}
		if match.Duplicate || match.Blocked {
			t.Fatalf("same game new event must be allowed, got %+v", match)
		}
	})

	t.Run("cross_lingual_winner_translation_not_blocked_for_replication", func(t *testing.T) {
		used := []db.TopicAngle{{
			ID:          "ang_win",
			TopicID:     "top_hit",
			AngleTitle:  "Why the secret economy in Vice City works",
			HookSummary: "Players exploit a hidden market cycle",
		}}
		vecs := map[string][]float32{"ang_win": makeUnitVec(0.91)}

		rep := FindNearestAngle(
			"Чому працює таємна економіка у Вайс-Сіті",
			"Гравці використовують прихований цикл ринку",
			used,
			basis,
			vecs,
			SemanticOpts{AllowReplication: true},
		)
		if rep == nil {
			t.Fatal("expected cross-lingual match for editor display")
		}
		if rep.Method != "semantic" || !rep.Duplicate {
			t.Fatalf("expected cross-lingual match to be detected, got %+v", rep)
		}
		if rep.Blocked {
			t.Fatalf("intentional winner replication must NEVER be blocked, got %+v", rep)
		}

		// Without AllowReplication, the same cross-lingual paraphrase is blocked.
		nonRep := FindNearestAngle(
			"Чому працює таємна економіка у Вайс-Сіті",
			"Гравці використовують прихований цикл ринку",
			used,
			basis,
			vecs,
			SemanticOpts{AllowReplication: false},
		)
		if nonRep == nil || !nonRep.Blocked {
			t.Fatalf("expected non-replication cross-lingual duplicate to be blocked, got %+v", nonRep)
		}
	})
}

func TestFindNearestAngleLexicalFallback(t *testing.T) {
	used := []db.TopicAngle{{
		ID:          "ang_lex",
		TopicID:     "top_lex",
		AngleTitle:  "Why the secret economy in GTA 6 works",
		HookSummary: "Hidden market loop explained",
	}}
	match := FindNearestAngle("secret economy in GTA 6", "Hidden market loop", used, nil, nil, SemanticOpts{})
	if match == nil {
		t.Fatal("expected lexical fallback match when vectors are absent")
	}
	if match.Method != "lexical" || !match.Duplicate || !match.Blocked {
		t.Fatalf("unexpected lexical fallback match: %+v", match)
	}

	// Replication bypass applies to lexical matches as well.
	rep := FindNearestAngle("secret economy in GTA 6", "Hidden market loop", used, nil, nil, SemanticOpts{AllowReplication: true})
	if rep == nil || rep.Blocked {
		t.Fatalf("replication must not be blocked on lexical fallback, got %+v", rep)
	}

	// Empty history returns nil.
	if got := FindNearestAngle("any", "hook", nil, basis(384), nil, SemanticOpts{}); got != nil {
		t.Fatalf("expected nil for empty history, got %+v", got)
	}
}

func basis(dims int) []float32 {
	v := make([]float32, dims)
	if dims > 0 {
		v[0] = 1
	}
	return v
}
