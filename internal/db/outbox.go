package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"farms/internal/models"
	"farms/internal/monetize"
)

// Publication mirrors one row in the publications table.
type Publication struct {
	ID                 string  `json:"id"`
	VariantID          string  `json:"variant_id"`
	AccountID          string  `json:"account_id"`
	Platform           string  `json:"platform"`
	CaptionText        string  `json:"caption_text"`
	CommitPointReached int     `json:"commit_point_reached"`
	ScheduledAt        string  `json:"scheduled_at"`
	PublishedAt        *string `json:"published_at,omitempty"`
	ExternalPostID     *string `json:"external_post_id,omitempty"`
	PostURL            *string `json:"post_url,omitempty"`
	RedirectSlug       *string `json:"redirect_slug,omitempty"`
	TrackingURL        string  `json:"tracking_url,omitempty"`
	TrackerOrigin      string  `json:"-"`
	Status             string  `json:"status"`
	RetryCount         int     `json:"retry_count"`
	ErrorCode          *string `json:"error_code,omitempty"`
	ErrorReason        *string `json:"error_reason,omitempty"`
	CreatedAt          string  `json:"created_at"`
	UpdatedAt          string  `json:"updated_at"`
}

// PublicationDetail combines publication fields with brand/account/variant metadata for outbox export (never proxies).
type PublicationDetail struct {
	Visibility  string  `json:"studio_visibility"`
	NextRetryAt *string `json:"next_retry_at,omitempty"`
	Publication
	BrandID        string
	BrandName      string
	TargetTimezone string
	OfferURL       string
	CTAMode        string
	CTAText        string
	Handle         string
	ExecutionMode  string
	VideoPath      string
	CoverPath      string
	DurationSec    float64
	RenderManifest string `json:"-"`
}

// CreateOrGetPublication idempotently creates a SCHEDULED publication for (variant_id, account_id) when non-SUPERSEDED.
func (s *Store) CreateOrGetPublication(ctx context.Context, p Publication, now time.Time) (Publication, bool, error) {
	return s.createPublication(ctx, p, nil, now)
}

// ScheduleReadyPublication rechecks the exact variant used to plan a caption and slot.
func (s *Store) ScheduleReadyPublication(ctx context.Context, p Publication, v Variant, now time.Time) (Publication, bool, error) {
	return s.createPublication(ctx, p, &v, now)
}

func (s *Store) createPublication(ctx context.Context, p Publication, expected *Variant, now time.Time) (Publication, bool, error) {
	if strings.TrimSpace(p.ID) == "" {
		p.ID = "pub_" + shortHashHex(p.VariantID+":"+p.AccountID+":"+p.Platform+":"+FormatTime(now), 10)
	}
	if !models.IsValidSafeID(p.ID) {
		return Publication{}, false, fmt.Errorf("небезпечний publication_id %q", p.ID)
	}
	ts := FormatTime(now)
	var out Publication
	var existed bool

	err := s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		const selQ = `
SELECT id, variant_id, account_id, platform, caption_text, commit_point_reached,
       scheduled_at, published_at, external_post_id, post_url, redirect_slug, tracking_url,tracker_origin,
       status, retry_count, error_code, error_reason, created_at, updated_at
FROM publications
WHERE variant_id = ? AND account_id = ? AND status != 'SUPERSEDED'`
		existing, sErr := scanPublication(conn.QueryRowContext(ctx, selQ, p.VariantID, p.AccountID))
		if sErr == nil {
			out, existed = existing, true
			return nil
		}
		if !errors.Is(sErr, sql.ErrNoRows) {
			return sErr
		}

		if expected != nil {
			var ok bool
			err := conn.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM variants
 WHERE id=? AND status='READY' AND storyboard_hold=0 AND qc_status IN ('PASSED','FAILED')
 AND COALESCE(video_path,'')!='' AND updated_at=? AND script_json=? AND video_path=?)`,
				p.VariantID, expected.UpdatedAt, expected.ScriptJSON, expected.VideoPath).Scan(&ok)
			if err != nil {
				return err
			}
			if !ok || expected.ID != p.VariantID {
				return errVariantState
			}
			// Another process may have taken the time between the choice of it and this write.
			slots, err := ReadChannelSlots(ctx, conn, p.AccountID)
			if err != nil {
				return err
			}
			at, err := ParseTime(p.ScheduledAt)
			if err == nil {
				err = slots.Problem(at, now, "")
			}
			if err != nil {
				return err
			}
		}

		const insQ = `
INSERT INTO publications(
    id, variant_id, account_id, platform, caption_text, scheduled_at, redirect_slug, tracking_url, tracker_origin, status, created_at, updated_at
) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, 'SCHEDULED', ?, ?)`
		if _, iErr := conn.ExecContext(ctx, insQ, p.ID, p.VariantID, p.AccountID, p.Platform, p.CaptionText, p.ScheduledAt, p.RedirectSlug, p.TrackingURL, p.TrackerOrigin, ts, ts); iErr != nil {
			return iErr
		}
		// A client campaign on the channel may claim this slot for its CTA (0025).
		if sErr := StampCampaign(ctx, conn, p.ID, p.AccountID, now); sErr != nil {
			return sErr
		}
		if sErr := conn.QueryRowContext(ctx, "SELECT caption_text FROM publications WHERE id=?", p.ID).Scan(&p.CaptionText); sErr != nil {
			return sErr
		}
		p.Status, p.CreatedAt, p.UpdatedAt = string(models.PubScheduled), ts, ts
		out = p
		return nil
	})
	return out, existed, err
}

// AccountScheduledCountsByLocalDate counts non-superseded/non-failed publications per YYYY-MM-DD in tzName.
func (s *Store) AccountScheduledCountsByLocalDate(ctx context.Context, accountID, tzName string) (map[string]int, error) {
	if strings.TrimSpace(tzName) == "" {
		tzName = "UTC"
	}
	loc, err := time.LoadLocation(tzName)
	if err != nil {
		return nil, err
	}

	rows, err := s.reader.QueryContext(ctx, `
SELECT scheduled_at FROM publications
WHERE account_id = ? AND status NOT IN ('SUPERSEDED', 'FAILED', 'CANCELLED')`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	counts := make(map[string]int)
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if parsed, pErr := ParseTime(raw); pErr == nil {
			counts[parsed.In(loc).Format("2006-01-02")]++
		}
	}
	return counts, rows.Err()
}

// MarkPublicationExported moves a manual_outbox publication SCHEDULED -> EXPORTED. The folder holds the time and the text
// that the pass has read: a post that a person changed meanwhile is ErrPlanChanged and waits for a new folder.
func (s *Store) MarkPublicationExported(ctx context.Context, p Publication, now time.Time) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		res, err := c.ExecContext(ctx, `UPDATE publications SET status='EXPORTED',worker_boot_id=NULL,locked_at=NULL,next_retry_at=NULL,
 error_code=NULL,error_reason=NULL,updated_at=? WHERE id=? AND status='SCHEDULED' AND scheduled_at=? AND caption_text=?`,
			FormatTime(now), p.ID, p.ScheduledAt, p.CaptionText)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return errors.Join(ErrPlanChanged, err)
		}
		return nil
	})
}

// ConfirmPublication marks an EXPORTED publication as PUBLISHED and records post_url and published_at.
func (s *Store) ConfirmPublication(ctx context.Context, pubID, postURL string, now time.Time) error {
	return s.confirmPost(ctx, pubID, postURL, "", "EXPORTED", now)
}

// ListOutboxPublications returns manual_outbox publications with variant/brand/account details.
func (s *Store) ListOutboxPublications(ctx context.Context, statusFilter string) ([]PublicationDetail, error) {
	return s.listPublications(ctx, statusFilter, "manual_outbox")
}

func (s *Store) ListBrowserPublications(ctx context.Context, status string) ([]PublicationDetail, error) {
	return s.listPublications(ctx, status, "camoufox")
}

// ListAndroidPublications returns publications routed through adb_android.
func (s *Store) ListAndroidPublications(ctx context.Context, status string) ([]PublicationDetail, error) {
	return s.listPublications(ctx, status, "adb_android")
}

// ListMetaPublications returns publications routed through the official Instagram and Threads API.
func (s *Store) ListMetaPublications(ctx context.Context, status string) ([]PublicationDetail, error) {
	return s.listPublications(ctx, status, "official_api")
}

func (s *Store) listPublications(ctx context.Context, statusFilter, mode string) ([]PublicationDetail, error) {
	q := `
SELECT p.id, p.variant_id, p.account_id, p.platform, p.caption_text, p.commit_point_reached,
       p.scheduled_at, p.published_at, p.external_post_id, p.post_url, p.redirect_slug,p.tracking_url,p.tracker_origin,
       p.status, p.retry_count, p.error_code, p.error_reason, p.created_at, p.updated_at,p.next_retry_at,coalesce(p.studio_visibility,''),
       b.id, b.name, b.target_timezone, coalesce(nullif(p.tracking_url,''),v.resolved_offer_url),
       CASE v.cta_applied WHEN 1 THEN pa.cta_mode ELSE 'none' END,
       CASE v.cta_applied WHEN 1 THEN COALESCE(NULLIF(pa.cta_text_override, ''), b.cta_text) ELSE '' END,
       pa.handle, pa.execution_mode,
       COALESCE(v.video_path, ''), COALESCE(v.cover_path, ''), COALESCE(v.duration_sec, 0), v.render_manifest
FROM publications p
JOIN variants v ON v.id = p.variant_id
JOIN brands b ON b.id = v.brand_id
JOIN platform_accounts pa ON pa.id = p.account_id
LEFT JOIN account_device_bindings adb ON adb.account_id = pa.id
WHERE (CASE WHEN adb.device_id IS NOT NULL THEN 'adb_android'
            WHEN pa.execution_mode='official_api' AND pa.platform IN ('instagram','threads') THEN 'official_api'
            ELSE pa.publish_mode END) = ?1
  AND (?1 = 'official_api' OR adb.device_id IS NOT NULL OR pa.execution_mode='manual_outbox' OR pa.publish_mode='camoufox')`
	args := []any{mode}
	if strings.TrimSpace(statusFilter) != "" {
		q += " AND p.status = ?"
		args = append(args, strings.TrimSpace(statusFilter))
	}
	q += " ORDER BY pa.priority ASC, p.scheduled_at ASC, p.id ASC"

	rows, err := s.reader.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []PublicationDetail
	for rows.Next() {
		var d PublicationDetail
		err := rows.Scan(
			&d.ID, &d.VariantID, &d.AccountID, &d.Platform, &d.CaptionText, &d.CommitPointReached,
			&d.ScheduledAt, &d.PublishedAt, &d.ExternalPostID, &d.PostURL, &d.RedirectSlug, &d.TrackingURL, &d.TrackerOrigin,
			&d.Status, &d.RetryCount, &d.ErrorCode, &d.ErrorReason, &d.CreatedAt, &d.UpdatedAt, &d.NextRetryAt, &d.Visibility,
			&d.BrandID, &d.BrandName, &d.TargetTimezone, &d.OfferURL,
			&d.CTAMode, &d.CTAText,
			&d.Handle, &d.ExecutionMode,
			&d.VideoPath, &d.CoverPath, &d.DurationSec, &d.RenderManifest,
		)
		if err != nil {
			return nil, err
		}
		d.OfferURL = monetize.ForPlatform(d.OfferURL, d.Platform)
		out = append(out, d)
	}
	return out, rows.Err()
}

func scanPublication(r rowScanner) (Publication, error) {
	var p Publication
	err := r.Scan(
		&p.ID, &p.VariantID, &p.AccountID, &p.Platform, &p.CaptionText, &p.CommitPointReached,
		&p.ScheduledAt, &p.PublishedAt, &p.ExternalPostID, &p.PostURL, &p.RedirectSlug, &p.TrackingURL, &p.TrackerOrigin,
		&p.Status, &p.RetryCount, &p.ErrorCode, &p.ErrorReason, &p.CreatedAt, &p.UpdatedAt,
	)
	return p, err
}
