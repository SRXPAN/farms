package db

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"farms/internal/models"
)

// Source mirrors one donor media record in the sources table.
type Source struct {
	ID             string   `json:"id"`
	URL            string   `json:"url"`
	OriginPlatform string   `json:"origin_platform"`
	ExternalID     string   `json:"external_id"`
	Title          string   `json:"title"`
	DurationSec    *float64 `json:"duration_sec,omitempty"`
	Width          *int     `json:"width,omitempty"`
	Height         *int     `json:"height,omitempty"`
	SourceType     *string  `json:"source_type,omitempty"`
	TriageJSON     string   `json:"triage_json"`
	ViralScore     *float64 `json:"viral_score,omitempty"`
	AudioPath      *string  `json:"audio_path,omitempty"`
	MediaPath      *string  `json:"media_path,omitempty"`
	Status         string   `json:"status"`
	RetryCount     int      `json:"retry_count"`
	ErrorCode      *string  `json:"error_code,omitempty"`
	ErrorReason    *string  `json:"error_reason,omitempty"`
	CreatedAt      string   `json:"created_at"`
	UpdatedAt      string   `json:"updated_at"`
	NextRetryAt    *string  `json:"next_retry_at,omitempty"` // set while waiting in retry backoff
	State          string   `json:"state"`                   // see sourceState
	RetryOverdue   bool     `json:"retry_overdue,omitempty"` // the retry was due and never ran
}

// ParseSourceURL extracts canonical (origin_platform, external_id) and a deterministic
// path-safe ASCII source_id from a donor URL.
func ParseSourceURL(rawURL string) (platform, externalID, sourceID string, err error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return "", "", "", errors.New("URL джерела не може бути порожнім")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", "", "", fmt.Errorf("некоректний URL %q: %w", trimmed, err)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || strings.TrimSpace(u.Hostname()) == "" {
		return "", "", "", fmt.Errorf("очікується http:// або https:// URL з хостом, отримано %q", trimmed)
	}

	host := strings.ToLower(u.Hostname())
	host = strings.TrimPrefix(host, "www.")
	host = strings.TrimPrefix(host, "m.")
	segs := splitNonEmptyPath(u.Path)

	switch {
	case host == "youtu.be" && len(segs) >= 1:
		platform, externalID = "youtube", segs[0]
	case (host == "youtube.com" || host == "youtube-nocookie.com" || strings.HasSuffix(host, ".youtube.com")):
		switch {
		case len(segs) >= 1 && segs[0] == "watch" && strings.TrimSpace(u.Query().Get("v")) != "":
			platform, externalID = "youtube", strings.TrimSpace(u.Query().Get("v"))
		case len(segs) >= 2 && (segs[0] == "shorts" || segs[0] == "live" || segs[0] == "embed"):
			platform, externalID = "youtube", segs[1]
		}
	case (host == "tiktok.com" || strings.HasSuffix(host, ".tiktok.com")):
		for i := 0; i+1 < len(segs); i++ {
			if segs[i] == "video" || segs[i] == "photo" {
				platform, externalID = "tiktok", segs[i+1]
				break
			}
		}
	case (host == "instagram.com" || strings.HasSuffix(host, ".instagram.com")):
		if len(segs) >= 2 && (segs[0] == "reel" || segs[0] == "reels" || segs[0] == "p") {
			platform, externalID = "instagram", segs[1]
		}
	case host == "x.com" || host == "twitter.com":
		for i := 0; i+1 < len(segs); i++ {
			if segs[i] == "status" {
				platform, externalID = "x", segs[i+1]
				break
			}
		}
	}

	if platform == "" || externalID == "" {
		platform = sanitizeSafePart(host, 18)
		if platform == "" {
			platform = "web"
		}
		externalID = shortHashHex(trimmed, 12)
	}

	sourceID = buildSafeSourceID(platform, externalID)
	if !models.IsValidSafeID(sourceID) {
		return "", "", "", fmt.Errorf("не вдалося сформувати безпечний source_id для %q", trimmed)
	}
	return platform, externalID, sourceID, nil
}

// AddOrGetSource idempotently inserts a donor into sources (PENDING) or returns the existing
// record when the same (origin_platform, external_id) is submitted again for Re-fanout.
func (s *Store) AddOrGetSource(ctx context.Context, rawURL string, now time.Time) (Source, bool, error) {
	return s.addSource(ctx, rawURL, Channel{}, now)
}

func (s *Store) AddChannelSource(ctx context.Context, rawURL string, ch Channel, now time.Time) (Source, bool, error) {
	if ch.ID == "" || ch.Brand == "" {
		return Source{}, false, errors.New("не вказано підписку донора")
	}
	return s.addSource(ctx, rawURL, ch, now)
}

func (s *Store) addSource(ctx context.Context, rawURL string, ch Channel, now time.Time) (Source, bool, error) {
	platform, extID, srcID, err := ParseSourceURL(rawURL)
	if err != nil {
		return Source{}, false, err
	}
	cleanURL := strings.TrimSpace(rawURL)
	if ch.ID != "" {
		if platform != ch.Platform {
			return Source{}, false, errors.New("платформа донора не відповідає підписці")
		}
		u, _ := url.Parse(rawURL)
		u.RawQuery, u.Fragment = "", ""
		if platform == "youtube" {
			u.Path = "/watch"
			u.RawQuery = url.Values{"v": {extID}}.Encode()
			u.Host = "www.youtube.com"
		}
		cleanURL = u.String()
	}
	ts := FormatTime(now)

	var result Source
	var existed bool

	err = s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		bind := func(id string) error {
			if ch.ID == "" {
				return nil
			}
			var subscribed string
			if err := conn.QueryRowContext(ctx, `SELECT brand_id FROM source_channels WHERE id=? AND brand_id=? AND platform=? AND status='ACTIVE'`, ch.ID, ch.Brand, platform).Scan(&subscribed); err != nil {
				return err
			}
			if _, err := conn.ExecContext(ctx, "UPDATE sources SET channel_scoped=1 WHERE id=?", id); err != nil {
				return err
			}
			_, err := conn.ExecContext(ctx, "INSERT INTO source_brands(source_id,brand_id,channel_id) VALUES(?,?,?) ON CONFLICT DO NOTHING", id, subscribed, ch.ID)
			return err
		}
		const selQ = `
SELECT id, url, origin_platform, external_id, title, duration_sec, width, height,
       source_type, triage_json, viral_score, audio_path, media_path, status,
       retry_count, error_code, error_reason, created_at, updated_at, next_retry_at
FROM sources
WHERE origin_platform = ? AND external_id = ?`
		existing, scanErr := scanSource(conn.QueryRowContext(ctx, selQ, platform, extID))
		if scanErr == nil {
			result = existing
			existed = true
			return bind(existing.ID)
		}
		if !errors.Is(scanErr, sql.ErrNoRows) {
			return scanErr
		}

		const insQ = `
INSERT INTO sources(
    id, url, origin_platform, external_id, title, triage_json, status, created_at, updated_at
) VALUES(?, ?, ?, ?, '', '{}', 'PENDING', ?, ?)`
		if _, insErr := conn.ExecContext(ctx, insQ, srcID, cleanURL, platform, extID, ts, ts); insErr != nil {
			return insErr
		}
		result = Source{
			ID:             srcID,
			URL:            cleanURL,
			OriginPlatform: platform,
			ExternalID:     extID,
			TriageJSON:     "{}",
			Status:         string(models.SourcePending),
			State:          SourceQueued,
			CreatedAt:      ts,
			UpdatedAt:      ts,
		}
		return bind(result.ID)
	})
	return result, existed, err
}

// UpdateSourceTriage stores ffprobe/triage metadata and atomically moves a source DOWNLOADING -> TRIAGED.
func (s *Store) UpdateSourceTriage(
	ctx context.Context,
	id, title string,
	durationSec float64,
	width, height int,
	sourceType, triageJSON, audioPath, mediaPath string,
	now time.Time,
) error {
	if strings.TrimSpace(triageJSON) == "" {
		triageJSON = "{}"
	}
	ts := FormatTime(now)
	var audioArg, mediaArg any
	if strings.TrimSpace(audioPath) != "" {
		audioArg = audioPath
	}
	if strings.TrimSpace(mediaPath) != "" {
		mediaArg = mediaPath
	}

	return s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		if err := stillMine(ctx, conn, TableSources, id); err != nil {
			return err
		}
		const q = `
UPDATE sources
SET title = ?, duration_sec = ?, width = ?, height = ?, source_type = ?, triage_json = ?,
    audio_path = ?, media_path = ?, status = 'TRIAGED',
    worker_boot_id = NULL, locked_at = NULL, next_retry_at = NULL, error_code = NULL, error_reason = NULL, updated_at = ?
WHERE id = ? AND status = 'DOWNLOADING'
RETURNING id`
		var retID string
		err := conn.QueryRowContext(
			ctx, q,
			title, durationSec, width, height, sourceType, triageJSON,
			audioArg, mediaArg, ts, id,
		).Scan(&retID)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("джерело %q у статусі DOWNLOADING не знайдено", id)
		}
		return err
	})
}

// ListSources returns all donor records ordered newest-first.
func (s *Store) ListSources(ctx context.Context) ([]Source, error) {
	const q = `
SELECT id, url, origin_platform, external_id, title, duration_sec, width, height,
       source_type, triage_json, viral_score, audio_path, media_path, status,
       retry_count, error_code, error_reason, created_at, updated_at, next_retry_at
FROM sources
ORDER BY created_at DESC, id ASC`
	rows, err := s.reader.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Source
	for rows.Next() {
		src, sErr := scanSource(rows)
		if sErr != nil {
			return nil, sErr
		}
		out = append(out, src)
	}
	return out, rows.Err()
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanSource(r rowScanner) (Source, error) {
	var src Source
	err := r.Scan(
		&src.ID, &src.URL, &src.OriginPlatform, &src.ExternalID, &src.Title,
		&src.DurationSec, &src.Width, &src.Height, &src.SourceType, &src.TriageJSON,
		&src.ViralScore, &src.AudioPath, &src.MediaPath, &src.Status,
		&src.RetryCount, &src.ErrorCode, &src.ErrorReason, &src.CreatedAt, &src.UpdatedAt, &src.NextRetryAt,
	)
	src.State, src.RetryOverdue = sourceState(src, time.Now())
	return src, err
}

func splitNonEmptyPath(p string) []string {
	var out []string
	for _, seg := range strings.Split(p, "/") {
		if seg = strings.TrimSpace(seg); seg != "" {
			out = append(out, seg)
		}
	}
	return out
}

func sanitizeSafePart(s string, maxLen int) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
		if b.Len() >= maxLen {
			break
		}
	}
	return strings.Trim(b.String(), "_-")
}

func shortHashHex(s string, hexLen int) string {
	sum := sha256.Sum256([]byte(s))
	full := hex.EncodeToString(sum[:])
	if hexLen > len(full) {
		return full
	}
	return full[:hexLen]
}

func buildSafeSourceID(platform, externalID string) string {
	pSlug := sanitizeSafePart(platform, 12)
	if pSlug == "" {
		pSlug = "src"
	}
	eSlug := sanitizeSafePart(externalID, 28)
	hash := shortHashHex(platform+":"+externalID, 8)
	if eSlug == "" {
		return fmt.Sprintf("src_%s_%s", pSlug, hash)
	}
	return fmt.Sprintf("src_%s_%s_%s", pSlug, eSlug, hash)
}
