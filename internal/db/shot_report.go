package db

import "context"

// OCRAgreement compares the local text detector (topic_shots.text_hint_json, 0024) with the
// owner's own verdicts (manual=1): the acceptance measure of the PP-OCR detector (OSS #1).
type OCRAgreement struct {
	Manual       int            `json:"manual"`         // shots the owner judged by hand
	BadWithText  int            `json:"bad_with_text"`  // rejected by the owner, detector saw text
	BadClear     int            `json:"bad_clear"`      // rejected by the owner, detector saw nothing
	GoodWithText int            `json:"good_with_text"` // accepted by the owner, detector saw text (false alarm)
	GoodClear    int            `json:"good_clear"`
	Unscanned    int            `json:"unscanned"` // manual verdicts without a detector result yet
	Labels       map[string]int `json:"labels"`    // detector labels over all scanned shots
	ScannedShots int            `json:"scanned_shots"`
	TotalShots   int            `json:"total_shots"`
}

// ShotOCRAgreement builds the report over every topic shot.
func (s *Store) ShotOCRAgreement(ctx context.Context) (OCRAgreement, error) {
	out := OCRAgreement{Labels: map[string]int{}}
	rows, err := s.reader.QueryContext(ctx, `SELECT manual, is_clean,
 CASE WHEN text_hint_json IS NULL THEN '' ELSE coalesce(json_extract(text_hint_json,'$.label'),'') END
 FROM topic_shots`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var manual, clean bool
		var label string
		if err := rows.Scan(&manual, &clean, &label); err != nil {
			return out, err
		}
		out.TotalShots++
		if label != "" {
			out.ScannedShots++
			out.Labels[label]++
		}
		if !manual {
			continue
		}
		out.Manual++
		text := label != "" && label != "clear"
		switch {
		case label == "":
			out.Unscanned++
		case !clean && text:
			out.BadWithText++
		case !clean:
			out.BadClear++
		case text:
			out.GoodWithText++
		default:
			out.GoodClear++
		}
	}
	return out, rows.Err()
}

// MediaItem is a finished video or a long donor file for the duplicate report (OSS #9).
type MediaItem struct {
	Kind        string
	ID          string
	Path        string
	DurationSec float64
}

// ReportMedia lists rendered videos and downloaded donor files with their length.
func (s *Store) ReportMedia(ctx context.Context) ([]MediaItem, error) {
	rows, err := s.reader.QueryContext(ctx, `
SELECT 'video', id, video_path, coalesce(duration_sec,0) FROM variants WHERE coalesce(video_path,'')!=''
UNION ALL
SELECT 'source', id, media_path, coalesce(duration_sec,0) FROM sources
 WHERE coalesce(media_path,'')!='' AND origin_platform!=?`, TopicOrigin)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MediaItem
	for rows.Next() {
		var m MediaItem
		if err := rows.Scan(&m.Kind, &m.ID, &m.Path, &m.DurationSec); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
