package db

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// VariantExport keeps the actual saved bundle path of every exported variant revision.
type VariantExport struct {
	VariantID  string `json:"variant_id"`
	BrandID    string `json:"brand_id"`
	Revision   string `json:"revision"`
	SavedPath  string `json:"saved_path"`
	FolderPath string `json:"folder_path"`
	MP4SHA256  string `json:"mp4_sha256"`
	FilesJSON  string `json:"files_json"`
	ExportedAt string `json:"exported_at"`
}

// VariantReviewNote stores user bookmarks, custom SRT cue edits, and self-check flags scoped to brand+variant+revision.
type VariantReviewNote struct {
	BrandID       string `json:"brand_id"`
	VariantID     string `json:"variant_id"`
	Revision      string `json:"revision"`
	CuesJSON      string `json:"cues_json"`
	BookmarksJSON string `json:"bookmarks_json"`
	ChecksJSON    string `json:"checks_json"`
	UpdatedAt     string `json:"updated_at"`
}

// SaveVariantExport upserts the latest exported bundle record for a variant revision.
func (s *Store) SaveVariantExport(ctx context.Context, rec VariantExport) error {
	if rec.Revision == "" {
		rec.Revision = "v1"
	}
	if rec.FilesJSON == "" {
		rec.FilesJSON = "[]"
	}
	if rec.ExportedAt == "" {
		rec.ExportedAt = FormatTime(time.Now())
	}
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		_, err := c.ExecContext(ctx, `INSERT INTO variant_exports(variant_id, brand_id, revision, saved_path, folder_path, mp4_sha256, files_json, exported_at)
 VALUES(?,?,?,?,?,?,?,?)
 ON CONFLICT(variant_id, revision) DO UPDATE SET
  brand_id=excluded.brand_id,
  saved_path=excluded.saved_path,
  folder_path=excluded.folder_path,
  mp4_sha256=excluded.mp4_sha256,
  files_json=excluded.files_json,
  exported_at=excluded.exported_at`,
			rec.VariantID, rec.BrandID, rec.Revision, rec.SavedPath, rec.FolderPath, rec.MP4SHA256, rec.FilesJSON, rec.ExportedAt)
		return err
	})
}

// LatestVariantExport returns the most recent saved bundle for a variant, if any.
func (s *Store) LatestVariantExport(ctx context.Context, variantID string) (VariantExport, bool, error) {
	var rec VariantExport
	err := s.reader.QueryRowContext(ctx, `SELECT variant_id, brand_id, revision, saved_path, folder_path, mp4_sha256, files_json, exported_at
 FROM variant_exports WHERE variant_id=? ORDER BY exported_at DESC LIMIT 1`, variantID).
		Scan(&rec.VariantID, &rec.BrandID, &rec.Revision, &rec.SavedPath, &rec.FolderPath, &rec.MP4SHA256, &rec.FilesJSON, &rec.ExportedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return VariantExport{}, false, nil
	}
	if err != nil {
		return VariantExport{}, false, err
	}
	return rec, true, nil
}

// ListVariantExports returns the latest saved export for every variant (optionally narrowed by brand).
func (s *Store) ListVariantExports(ctx context.Context, brandID string) ([]VariantExport, error) {
	query := `SELECT e.variant_id, e.brand_id, e.revision, e.saved_path, e.folder_path, e.mp4_sha256, e.files_json, e.exported_at
 FROM variant_exports e
 WHERE e.exported_at = (SELECT max(x.exported_at) FROM variant_exports x WHERE x.variant_id = e.variant_id)`
	var args []any
	if brandID != "" {
		query += ` AND e.brand_id = ?`
		args = append(args, brandID)
	}
	query += ` ORDER BY e.exported_at DESC`
	rows, err := s.reader.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []VariantExport{}
	for rows.Next() {
		var rec VariantExport
		if err := rows.Scan(&rec.VariantID, &rec.BrandID, &rec.Revision, &rec.SavedPath, &rec.FolderPath, &rec.MP4SHA256, &rec.FilesJSON, &rec.ExportedAt); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// SaveVariantReviewNote stores user bookmarks/cue edits/checks for one brand+variant+revision.
func (s *Store) SaveVariantReviewNote(ctx context.Context, note VariantReviewNote) error {
	if note.Revision == "" {
		note.Revision = "v1"
	}
	if note.CuesJSON == "" {
		note.CuesJSON = "[]"
	}
	if note.BookmarksJSON == "" {
		note.BookmarksJSON = "[]"
	}
	if note.ChecksJSON == "" {
		note.ChecksJSON = "[]"
	}
	if note.UpdatedAt == "" {
		note.UpdatedAt = FormatTime(time.Now())
	}
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		_, err := c.ExecContext(ctx, `INSERT INTO variant_review_notes(brand_id, variant_id, revision, cues_json, bookmarks_json, checks_json, updated_at)
 VALUES(?,?,?,?,?,?,?)
 ON CONFLICT(brand_id, variant_id, revision) DO UPDATE SET
  cues_json=excluded.cues_json,
  bookmarks_json=excluded.bookmarks_json,
  checks_json=excluded.checks_json,
  updated_at=excluded.updated_at`,
			note.BrandID, note.VariantID, note.Revision, note.CuesJSON, note.BookmarksJSON, note.ChecksJSON, note.UpdatedAt)
		return err
	})
}

// GetVariantReviewNote reads saved review notes for a brand+variant+revision.
func (s *Store) GetVariantReviewNote(ctx context.Context, brandID, variantID, revision string) (VariantReviewNote, bool, error) {
	if revision == "" {
		revision = "v1"
	}
	var note VariantReviewNote
	err := s.reader.QueryRowContext(ctx, `SELECT brand_id, variant_id, revision, cues_json, bookmarks_json, checks_json, updated_at
 FROM variant_review_notes WHERE brand_id=? AND variant_id=? AND revision=?`, brandID, variantID, revision).
		Scan(&note.BrandID, &note.VariantID, &note.Revision, &note.CuesJSON, &note.BookmarksJSON, &note.ChecksJSON, &note.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return VariantReviewNote{}, false, nil
	}
	if err != nil {
		return VariantReviewNote{}, false, err
	}
	return note, true, nil
}
