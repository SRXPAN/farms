package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"farms/internal/monetize"
)

// Topic is one Topic-First Autopilot theme ("GTA 6") owned by a brand.
type Topic struct {
	ID              string   `json:"id"`
	BrandID         string   `json:"brand_id"`
	Query           string   `json:"query"`
	SearchModifiers []string `json:"search_modifiers"`
	AngleBrief      string   `json:"angle_brief"`
	Language        string   `json:"language"`
	Status          string   `json:"status"`
	ErrorReason     string   `json:"error_reason"`
	CreatedAt       string   `json:"created_at"`
	UpdatedAt       string   `json:"updated_at"`
	// Aggregates filled by ListTopics.
	ShotsClean       int  `json:"shots_clean"`
	ShotsRejected    int  `json:"shots_rejected"`
	ShotsUntagged    int  `json:"shots_untagged"`
	ShotsScanned     int  `json:"shots_scanned"` // seen by PP-OCR, whatever the verdict
	ShotsText        int  `json:"shots_text"`    // of these, with any text on the picture
	AnglesUsed       int  `json:"angles_used"`
	ShareFootage     bool `json:"share_footage"`
	AutopilotEnabled bool `json:"autopilot_enabled"`
	PostsPerDay      int  `json:"posts_per_day"`
	MinCleanShots    int  `json:"min_clean_shots"`
	// Overrides of the brand policy. Empty fields inherit.
	monetize.Policy
	ScoutRound int    `json:"-"`     // finished footage searches
	Genre      string `json:"genre"` // empty keeps the old route of the topic
}

// TopicAngle remembers an angle already turned into a video so storyboards never repeat it.
type TopicAngle struct {
	ID          string `json:"id"`
	TopicID     string `json:"topic_id"`
	AngleTitle  string `json:"angle_title"`
	HookSummary string `json:"hook_summary"`
	VariantID   string `json:"variant_id"`
	UsedAt      string `json:"used_at"`
}

// Topic statuses.
const (
	TopicNew      = "NEW"
	TopicScouting = "SCOUTING"
	TopicReady    = "READY"
	TopicFailed   = "FAILED"
)

// CreateTopic stores a new topic; the language is inherited from the brand.
func (s *Store) CreateTopic(ctx context.Context, brandID, query string, modifiers []string, now time.Time) (Topic, error) {
	query = strings.TrimSpace(query)
	if query == "" || utf8.RuneCountInString(query) > 120 {
		return Topic{}, errors.New("тема має бути від 1 до 120 символів")
	}
	brand, err := s.GetBrandByID(ctx, brandID)
	if err != nil {
		return Topic{}, fmt.Errorf("бренд %q не знайдено", brandID)
	}
	clean := make([]string, 0, len(modifiers))
	for _, m := range modifiers {
		if m = strings.TrimSpace(m); m != "" {
			clean = append(clean, m)
		}
	}
	modsJSON, _ := json.Marshal(clean)
	ts := FormatTime(now)
	t := Topic{ID: "top_" + shortHashHex(brandID+":"+strings.ToLower(query), 12), BrandID: brandID, Query: query,
		SearchModifiers: clean, Language: brand.Language, Status: TopicNew, PostsPerDay: 1, MinCleanShots: 8, CreatedAt: ts, UpdatedAt: ts}
	err = s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		if err := freeTopicID(ctx, conn, &t); err != nil {
			return err
		}
		_, iErr := conn.ExecContext(ctx, `
INSERT INTO topics(id, brand_id, query, search_modifiers, language, status, created_at, updated_at)
VALUES(?, ?, ?, ?, ?, 'NEW', ?, ?)`, t.ID, brandID, query, string(modsJSON), t.Language, ts, ts)
		if iErr != nil && strings.Contains(strings.ToLower(iErr.Error()), "unique") {
			return fmt.Errorf("тема %q для цього бренду вже існує", query)
		}
		return iErr
	})
	return t, err
}

const topicSelect = `
SELECT t.id, t.brand_id, t.query, t.search_modifiers, COALESCE(t.angle_brief, ''), t.language, t.status, COALESCE(t.error_reason, ''),
       t.created_at, t.updated_at,
       (SELECT COUNT(*) FROM topic_shots s WHERE s.topic_id = t.id AND s.is_clean = 1),
       (SELECT COUNT(*) FROM topic_shots s WHERE s.topic_id = t.id AND s.is_clean = 0),
       (SELECT COUNT(*) FROM topic_shots s WHERE s.topic_id = t.id AND s.is_clean IS NULL),
       (SELECT COUNT(*) FROM topic_shots s WHERE s.topic_id = t.id AND s.text_hint_json IS NOT NULL),
       (SELECT COUNT(*) FROM topic_shots s WHERE s.topic_id = t.id AND json_extract(s.text_hint_json,'$.hits') > 0),
       (SELECT COUNT(*) FROM topic_angles a WHERE a.topic_id = t.id), t.autopilot_enabled,t.posts_per_day,t.min_clean_shots,
       COALESCE(t.target_duration_preset, ''), COALESCE(t.cta_rotation_mode, ''), COALESCE(t.auto_approve_policy, ''), t.scout_round,t.share_footage,
       COALESCE((SELECT e.genre FROM topic_editorial e WHERE e.topic_id = t.id), '')
FROM topics t`

func scanTopic(r rowScanner) (Topic, error) {
	var t Topic
	var mods string
	err := r.Scan(&t.ID, &t.BrandID, &t.Query, &mods, &t.AngleBrief, &t.Language, &t.Status, &t.ErrorReason, &t.CreatedAt, &t.UpdatedAt,
		&t.ShotsClean, &t.ShotsRejected, &t.ShotsUntagged, &t.ShotsScanned, &t.ShotsText, &t.AnglesUsed, &t.AutopilotEnabled, &t.PostsPerDay, &t.MinCleanShots,
		&t.Preset, &t.CTA, &t.Approve, &t.ScoutRound, &t.ShareFootage, &t.Genre)
	if err == nil {
		_ = json.Unmarshal([]byte(mods), &t.SearchModifiers)
	}
	return t, err
}

// TopicPatch holds optional edits for a topic's title, search modifiers and editorial angle brief.
type TopicPatch struct {
	Query           *string
	SearchModifiers *[]string
	AngleBrief      *string
}

// UpdateTopicDetails applies partial edits to a topic and returns the updated row with counters.
func (s *Store) UpdateTopicDetails(ctx context.Context, id string, patch TopicPatch, now time.Time) (Topic, error) {
	sets := make([]string, 0, 4)
	args := make([]any, 0, 5)
	var cleanQuery string
	if patch.Query != nil {
		cleanQuery = strings.TrimSpace(*patch.Query)
		if cleanQuery == "" || len([]rune(cleanQuery)) > 120 {
			return Topic{}, errors.New("тема має бути від 1 до 120 символів")
		}
		sets = append(sets, "query = ?")
		args = append(args, cleanQuery)
	}
	if patch.SearchModifiers != nil {
		clean := make([]string, 0, len(*patch.SearchModifiers))
		for _, m := range *patch.SearchModifiers {
			m = strings.TrimSpace(m)
			if m == "" {
				continue
			}
			if len([]rune(m)) > 240 {
				return Topic{}, errors.New("запит для пошуку має бути не довшим за 240 символів")
			}
			clean = append(clean, m)
			if len(clean) >= 24 {
				break
			}
		}
		modsJSON, _ := json.Marshal(clean)
		sets = append(sets, "search_modifiers = ?")
		args = append(args, string(modsJSON))
	}
	if patch.AngleBrief != nil {
		brief := strings.TrimSpace(*patch.AngleBrief)
		if len([]rune(brief)) > 600 {
			return Topic{}, errors.New("фокус / кут подачі має бути не довшим за 600 символів")
		}
		sets = append(sets, "angle_brief = ?")
		args = append(args, brief)
	}
	if len(sets) > 0 {
		sets = append(sets, "updated_at = ?")
		args = append(args, FormatTime(now), id)
		err := s.WithWriteTx(ctx, func(conn *sql.Conn) error {
			res, e := conn.ExecContext(ctx, "UPDATE topics SET "+strings.Join(sets, ", ")+" WHERE id = ?", args...)
			if e != nil {
				if strings.Contains(strings.ToLower(e.Error()), "unique") && cleanQuery != "" {
					return fmt.Errorf("тема %q для цього бренду вже існує", cleanQuery)
				}
				return e
			}
			n, rErr := res.RowsAffected()
			if rErr != nil {
				return rErr
			}
			if n == 0 {
				return fmt.Errorf("тему %s не знайдено", id)
			}
			return nil
		})
		if err != nil {
			return Topic{}, err
		}
	}
	return s.GetTopic(ctx, id)
}

// ListTopics returns all topics, newest first, with shot/angle counters.
func (s *Store) ListTopics(ctx context.Context) ([]Topic, error) {
	rows, err := s.reader.QueryContext(ctx, topicSelect+" ORDER BY t.created_at DESC, t.id ASC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Topic
	for rows.Next() {
		t, sErr := scanTopic(rows)
		if sErr != nil {
			return nil, sErr
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// GetTopic returns one topic with counters.
func (s *Store) GetTopic(ctx context.Context, id string) (Topic, error) {
	t, err := scanTopic(s.reader.QueryRowContext(ctx, topicSelect+" WHERE t.id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return Topic{}, fmt.Errorf("тему %s не знайдено", id)
	}
	return t, err
}

// SetTopicStatus updates the topic status and its last error (empty clears it).
func (s *Store) SetTopicStatus(ctx context.Context, id, status, reason string, now time.Time) error {
	return s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		_, err := conn.ExecContext(ctx, "UPDATE topics SET status = ?, error_reason = NULLIF(?, ''), updated_at = ? WHERE id = ?",
			status, reason, FormatTime(now), id)
		return err
	})
}

// AddTopicAngle records an angle used by a generated video.
func (s *Store) AddTopicAngle(ctx context.Context, a TopicAngle, now time.Time) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error { return addAngle(ctx, c, a, now) })
}

func addAngle(ctx context.Context, c *sql.Conn, a TopicAngle, now time.Time) error {
	ts := FormatTime(now)
	if a.ID == "" {
		a.ID = "ang_" + shortHashHex(a.TopicID+":"+a.AngleTitle+":"+ts, 12)
	}
	var duplicate int
	if err := c.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM topic_angles WHERE topic_id=? AND lower(trim(angle_title))=lower(trim(?)))", a.TopicID, a.AngleTitle).Scan(&duplicate); err != nil {
		return err
	}
	if duplicate != 0 {
		return fmt.Errorf("повтор кута теми")
	}
	_, err := c.ExecContext(ctx, `INSERT INTO topic_angles(id, topic_id, angle_title, hook_summary, variant_id, used_at) VALUES(?, ?, ?, ?, NULLIF(?, ''), ?)`,
		a.ID, a.TopicID, a.AngleTitle, a.HookSummary, a.VariantID, ts)
	return err
}

// ListTopicAngles returns used angles for a topic, oldest first.
func (s *Store) ListTopicAngles(ctx context.Context, topicID string) ([]TopicAngle, error) {
	rows, err := s.reader.QueryContext(ctx, `
SELECT id, topic_id, angle_title, hook_summary, COALESCE(variant_id, ''), used_at
FROM topic_angles WHERE topic_id = ? ORDER BY used_at ASC, id ASC`, topicID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TopicAngle
	for rows.Next() {
		var a TopicAngle
		if err := rows.Scan(&a.ID, &a.TopicID, &a.AngleTitle, &a.HookSummary, &a.VariantID, &a.UsedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
