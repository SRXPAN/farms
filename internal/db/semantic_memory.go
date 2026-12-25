package db

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

// SemanticVector stores one persisted float32 embedding vector in semantic_embeddings.
type SemanticVector struct {
	EntityType   string    `json:"entity_type"`
	EntityID     string    `json:"entity_id"`
	BrandID      string    `json:"brand_id"`
	Language     string    `json:"language"`
	TextHash     string    `json:"text_hash"`
	ModelID      string    `json:"model_id"`
	ModelVersion string    `json:"model_version"`
	Dims         int       `json:"dims"`
	Vector       []float32 `json:"vector"`
	CreatedAt    string    `json:"created_at"`
}

// EncodeFloat32Vec packs a float32 slice as little-endian bytes for SQLite BLOB storage.
func EncodeFloat32Vec(v []float32) []byte {
	buf := make([]byte, len(v)*4)
	for i, x := range v {
		binary.LittleEndian.PutUint32(buf[i*4:], math.Float32bits(x))
	}
	return buf
}

// DecodeFloat32Vec unpacks little-endian float32 bytes from SQLite BLOB storage.
func DecodeFloat32Vec(b []byte) ([]float32, error) {
	if len(b)%4 != 0 {
		return nil, fmt.Errorf("некоректна довжина вектора: %d байт", len(b))
	}
	out := make([]float32, len(b)/4)
	for i := range out {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
	}
	return out, nil
}

// CosineSimilarity returns cosine similarity in [-1, 1] for two equal-length float32 vectors.
// Returns 0 when either vector is empty, zero-norm, or lengths differ.
func CosineSimilarity(a, b []float32) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot, normA, normB float64
	for i := range a {
		x, y := float64(a[i]), float64(b[i])
		dot += x * y
		normA += x * x
		normB += y * y
	}
	if normA <= 0 || normB <= 0 {
		return 0
	}
	return dot / (math.Sqrt(normA) * math.Sqrt(normB))
}

func validSemanticEntityType(t string) bool {
	switch t {
	case "topic", "angle", "feed_item", "variant":
		return true
	default:
		return false
	}
}

// UpsertSemanticEmbedding inserts or updates one embedding row in semantic_embeddings.
func (s *Store) UpsertSemanticEmbedding(ctx context.Context, v SemanticVector, now time.Time) error {
	if !validSemanticEntityType(v.EntityType) {
		return fmt.Errorf("невідомий entity_type: %q", v.EntityType)
	}
	if strings.TrimSpace(v.EntityID) == "" || strings.TrimSpace(v.ModelID) == "" || strings.TrimSpace(v.TextHash) == "" {
		return errors.New("entity_id, model_id і text_hash обов'язкові")
	}
	if len(v.Vector) == 0 || len(v.Vector) > 2048 {
		return fmt.Errorf("недопустима розмірність вектора: %d", len(v.Vector))
	}
	dims := len(v.Vector)
	ver := strings.TrimSpace(v.ModelVersion)
	if ver == "" {
		ver = "1"
	}
	ts := v.CreatedAt
	if ts == "" {
		ts = FormatTime(now)
	}
	blob := EncodeFloat32Vec(v.Vector)
	return s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		_, err := conn.ExecContext(ctx, `
INSERT INTO semantic_embeddings(entity_type, entity_id, brand_id, language, text_hash, model_id, model_version, dims, vector_blob, created_at)
VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(entity_type, entity_id, model_id) DO UPDATE SET
  brand_id = excluded.brand_id,
  language = excluded.language,
  text_hash = excluded.text_hash,
  model_version = excluded.model_version,
  dims = excluded.dims,
  vector_blob = excluded.vector_blob,
  created_at = excluded.created_at`,
			v.EntityType, v.EntityID, v.BrandID, v.Language, v.TextHash, v.ModelID, ver, dims, blob, ts)
		return err
	})
}

// ListSemanticEmbeddings returns stored embeddings matching the non-empty filters.
func (s *Store) ListSemanticEmbeddings(ctx context.Context, brandID, entityType, modelID string) ([]SemanticVector, error) {
	var conds []string
	var args []any
	if brandID != "" {
		conds = append(conds, "brand_id = ?")
		args = append(args, brandID)
	}
	if entityType != "" {
		conds = append(conds, "entity_type = ?")
		args = append(args, entityType)
	}
	if modelID != "" {
		conds = append(conds, "model_id = ?")
		args = append(args, modelID)
	}
	query := `SELECT entity_type, entity_id, brand_id, language, text_hash, model_id, model_version, dims, vector_blob, created_at FROM semantic_embeddings`
	if len(conds) > 0 {
		query += " WHERE " + strings.Join(conds, " AND ")
	}
	query += " ORDER BY created_at DESC, entity_id ASC"
	rows, err := s.reader.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []SemanticVector
	for rows.Next() {
		var item SemanticVector
		var blob []byte
		if err := rows.Scan(&item.EntityType, &item.EntityID, &item.BrandID, &item.Language,
			&item.TextHash, &item.ModelID, &item.ModelVersion, &item.Dims, &blob, &item.CreatedAt); err != nil {
			return nil, err
		}
		vec, err := DecodeFloat32Vec(blob)
		if err != nil {
			return nil, err
		}
		if len(vec) != item.Dims {
			return nil, fmt.Errorf("розмірність вектора %s не збігається (%d != %d)", item.EntityID, len(vec), item.Dims)
		}
		item.Vector = vec
		out = append(out, item)
	}
	return out, rows.Err()
}
