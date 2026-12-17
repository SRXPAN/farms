package db

import (
	"context"
	"database/sql"
	"math/bits"
	"strconv"
	"strings"
)

// MaxShotHammingDistance is the maximum 64-bit Hamming distance considered a perceptual duplicate.
const MaxShotHammingDistance = 6

// ShotHashPair stores perceptual hashes of a topic shot along with its topic and brand ownership.
type ShotHashPair struct {
	ShotID  string
	TopicID string
	BrandID string
	DHash   string
	PHash   string
}

type sqlQueryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// NormalizeHashHex trims and lowercases a 64-bit hex perceptual hash, returning "" if invalid.
func NormalizeHashHex(h string) string {
	h = strings.ToLower(strings.TrimSpace(h))
	if len(h) != 16 {
		return ""
	}
	for i := 0; i < len(h); i++ {
		c := h[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return ""
		}
	}
	return h
}

// HammingDistanceHex computes the 64-bit Hamming distance between two 16-char hex hashes.
func HammingDistanceHex(a, b string) (int, bool) {
	na := NormalizeHashHex(a)
	nb := NormalizeHashHex(b)
	if na == "" || nb == "" {
		return 0, false
	}
	va, err := strconv.ParseUint(na, 16, 64)
	if err != nil {
		return 0, false
	}
	vb, err := strconv.ParseUint(nb, 16, 64)
	if err != nil {
		return 0, false
	}
	return bits.OnesCount64(va ^ vb), true
}

// IsPerceptualDuplicate reports whether dhash or phash matches any existing shot within maxDist bits.
func IsPerceptualDuplicate(dhash, phash string, existing []ShotHashPair, maxDist int) (string, bool) {
	if maxDist < 0 {
		return "", false
	}
	nd := NormalizeHashHex(dhash)
	np := NormalizeHashHex(phash)
	if nd == "" && np == "" {
		return "", false
	}
	for _, e := range existing {
		if nd != "" {
			if dist, ok := HammingDistanceHex(nd, e.DHash); ok && dist <= maxDist {
				return e.ShotID, true
			}
		}
		if np != "" {
			if dist, ok := HammingDistanceHex(np, e.PHash); ok && dist <= maxDist {
				return e.ShotID, true
			}
		}
	}
	return "", false
}

// ListAllShotHashes returns all non-empty perceptual shot hashes across every brand and topic.
func (s *Store) ListAllShotHashes(ctx context.Context) ([]ShotHashPair, error) {
	return queryAllShotHashes(ctx, s.reader)
}

func queryAllShotHashes(ctx context.Context, q sqlQueryer) ([]ShotHashPair, error) {
	rows, err := q.QueryContext(ctx, `
SELECT sh.id, sh.topic_id, t.brand_id, sh.dhash, sh.phash
FROM topic_shots sh
JOIN topics t ON t.id = sh.topic_id
WHERE sh.dhash != '' OR sh.phash != ''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ShotHashPair
	for rows.Next() {
		var p ShotHashPair
		if err := rows.Scan(&p.ShotID, &p.TopicID, &p.BrandID, &p.DHash, &p.PHash); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
