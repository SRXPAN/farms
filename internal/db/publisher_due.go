package db

import (
	"context"
	"strings"
	"time"

	"farms/internal/monetize"
)

// DueAutoPublication bundles a due publication with its joined PublisherAccount in one SQL query,
// eliminating N+1 account lookups and full-history scans during publisher runs.
type DueAutoPublication struct {
	Detail  PublicationDetail
	Account PublisherAccount
}

// ListDueAutoPublications fetches SCHEDULED, Meta polls and explicit non-Meta EXPORTED
// publications routed to camoufox, adb_android, or official_api (Meta) with joined account data.
func (s *Store) ListDueAutoPublications(ctx context.Context, accountID, pubID string) ([]DueAutoPublication, error) {
	q := `
SELECT p.id, p.variant_id, p.account_id, p.platform, p.caption_text, p.commit_point_reached,
       p.scheduled_at, p.published_at, p.external_post_id, p.post_url, p.redirect_slug, p.tracking_url, p.tracker_origin,
       p.status, p.retry_count, p.error_code, p.error_reason, p.created_at, p.updated_at, p.next_retry_at, coalesce(p.studio_visibility,''),
       b.id, b.name, b.target_timezone, coalesce(nullif(p.tracking_url,''), v.resolved_offer_url),
       CASE v.cta_applied WHEN 1 THEN a.cta_mode ELSE 'none' END,
       CASE v.cta_applied WHEN 1 THEN COALESCE(NULLIF(a.cta_text_override, ''), b.cta_text) ELSE '' END,
       a.handle, a.execution_mode,
       COALESCE(v.video_path, ''), COALESCE(v.cover_path, ''), COALESCE(v.duration_sec, 0), v.render_manifest,
       a.id, a.brand_id, a.platform, a.handle, a.execution_mode, a.proxy_id, a.adb_serial,
       a.profile_dir, a.account_status, a.warmup_started_at, a.warmup_days, a.cooldown_until,
       a.max_posts_per_day, a.posting_window_start, a.posting_window_end, a.cta_mode, a.cta_text_override, a.created_at, a.updated_at,
       CASE
         WHEN adb.device_id IS NOT NULL THEN 'adb_android'
         WHEN a.execution_mode = 'official_api' AND a.platform IN ('instagram', 'threads') THEN 'meta_api'
         ELSE a.publish_mode
       END,
       coalesce(adb.device_id,''), coalesce(adb.app_package,''), a.proxy_env_key, a.default_visibility, a.session_status,
       a.health_status, a.last_error_screenshot, b.target_timezone, b.status
FROM publications p
JOIN variants v ON v.id = p.variant_id
JOIN brands b ON b.id = v.brand_id
JOIN platform_accounts a ON a.id = p.account_id
LEFT JOIN account_device_bindings adb ON adb.account_id = a.id
WHERE (adb.device_id IS NOT NULL OR a.publish_mode = 'camoufox' OR (a.execution_mode = 'official_api' AND a.platform IN ('instagram', 'threads')))
  AND (
    p.status = 'SCHEDULED'
    OR (a.execution_mode = 'official_api' AND p.status = 'PUBLISHING')
    OR (?2 != '' AND p.id = ?2 AND p.status = 'EXPORTED' AND a.execution_mode != 'official_api')
  )
  AND (p.status='PUBLISHING' OR ` + geoQueued + `)
  AND (?1 = '' OR p.account_id = ?1)
  AND (?2 = '' OR p.id = ?2)
ORDER BY a.priority ASC, p.scheduled_at ASC, p.id ASC`

	rows, err := s.reader.QueryContext(ctx, q, strings.TrimSpace(accountID), strings.TrimSpace(pubID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []DueAutoPublication
	for rows.Next() {
		var row DueAutoPublication
		d, a := &row.Detail, &row.Account
		if err := rows.Scan(
			&d.ID, &d.VariantID, &d.AccountID, &d.Platform, &d.CaptionText, &d.CommitPointReached,
			&d.ScheduledAt, &d.PublishedAt, &d.ExternalPostID, &d.PostURL, &d.RedirectSlug, &d.TrackingURL, &d.TrackerOrigin,
			&d.Status, &d.RetryCount, &d.ErrorCode, &d.ErrorReason, &d.CreatedAt, &d.UpdatedAt, &d.NextRetryAt, &d.Visibility,
			&d.BrandID, &d.BrandName, &d.TargetTimezone, &d.OfferURL,
			&d.CTAMode, &d.CTAText,
			&d.Handle, &d.ExecutionMode,
			&d.VideoPath, &d.CoverPath, &d.DurationSec, &d.RenderManifest,
			&a.ID, &a.BrandID, &a.Platform, &a.Handle, &a.ExecutionMode, &a.ProxyID, &a.ADBSerial,
			&a.ProfileDir, &a.AccountStatus, &a.WarmupStartedAt, &a.WarmupDays, &a.CooldownUntil,
			&a.MaxPostsPerDay, &a.PostingWindowStart, &a.PostingWindowEnd, &a.CTAMode, &a.CTATextOverride, &a.CreatedAt, &a.UpdatedAt,
			&a.Mode, &a.DeviceID, &a.AppPackage, &a.ProxyKey, &a.Visibility, &a.Session, &a.HealthStatus, &a.Screenshot, &a.Timezone, &a.BrandStatus,
		); err != nil {
			return nil, err
		}
		d.OfferURL = monetize.ForPlatform(d.OfferURL, d.Platform)
		out = append(out, row)
	}
	return out, rows.Err()
}

// LastPublishedByAccount returns the latest published_at UTC timestamp per account in one query.
func (s *Store) LastPublishedByAccount(ctx context.Context) (map[string]time.Time, error) {
	rows, err := s.reader.QueryContext(ctx, `
SELECT account_id, MAX(published_at)
FROM publications
WHERE status IN ('PUBLISHED', 'DRAFT_UPLOADED') AND published_at IS NOT NULL
GROUP BY account_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]time.Time)
	for rows.Next() {
		var id, raw string
		if err := rows.Scan(&id, &raw); err != nil {
			return nil, err
		}
		if t, pErr := ParseTime(raw); pErr == nil {
			out[id] = t
		}
	}
	return out, rows.Err()
}

// RecentPublishedTimestamps returns all published_at UTC timestamps since cutoff grouped by account
// so publisher can count per-timezone posts of the day in memory with zero N+1 queries.
func (s *Store) RecentPublishedTimestamps(ctx context.Context, since time.Time) (map[string][]time.Time, error) {
	rows, err := s.reader.QueryContext(ctx, `
SELECT account_id, published_at
FROM publications
WHERE status IN ('PUBLISHED', 'DRAFT_UPLOADED') AND published_at IS NOT NULL AND published_at >= ?`,
		FormatTime(since))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string][]time.Time)
	for rows.Next() {
		var id, raw string
		if err := rows.Scan(&id, &raw); err != nil {
			return nil, err
		}
		if t, pErr := ParseTime(raw); pErr == nil {
			out[id] = append(out[id], t)
		}
	}
	return out, rows.Err()
}
