package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"farms/internal/models"
)

type PublisherSettings struct {
	Mode       string `json:"publish_mode"`
	ProxyKey   string `json:"proxy_env_key"`
	Visibility string `json:"default_visibility"`
	DeviceID   string `json:"device_id,omitempty"`
	AppPackage string `json:"app_package,omitempty"`
}

type PublisherAccount struct {
	HealthStatus string `json:"health_status"`
	PlatformAccount
	PublisherSettings
	Session     string `json:"session_status"`
	Screenshot  string `json:"last_error_screenshot"`
	Timezone    string `json:"-"`
	BrandStatus string `json:"-"`
}

var proxyKey = regexp.MustCompile("^PROXY_[A-Z0-9_]{1,80}$")

func ValidVisibility(platform, value string) bool {
	switch platform {
	case "youtube":
		return value == "private" || value == "unlisted" || value == "public"
	case "tiktok":
		return value == "private" || value == "draft" || value == "public"
	case "instagram":
		return value == "private" || value == "draft" || value == "public"
	}
	return false
}

func (p *PublisherSettings) Validate(platform string) error {
	p.Mode = strings.TrimSpace(p.Mode)
	p.ProxyKey = strings.TrimSpace(p.ProxyKey)
	p.Visibility = strings.TrimSpace(p.Visibility)
	p.DeviceID = strings.TrimSpace(p.DeviceID)
	p.AppPackage = strings.TrimSpace(p.AppPackage)
	if p.Mode == "" {
		p.Mode = "manual_outbox"
	}
	if p.Visibility == "" {
		p.Visibility = "private"
	}
	if p.ProxyKey != "" && !proxyKey.MatchString(p.ProxyKey) {
		return errors.New("очікується назва PROXY_… без URL або пароля")
	}
	switch p.Mode {
	case "manual_outbox":
		if p.Visibility != "private" || p.ProxyKey != "" || p.DeviceID != "" || p.AppPackage != "" {
			return errors.New("налаштування браузера або Android доступні лише в режимах camoufox/adb_android")
		}
		return nil
	case "camoufox":
		if (platform != "youtube" && platform != "tiktok") || !ValidVisibility(platform, p.Visibility) || p.DeviceID != "" || p.AppPackage != "" {
			return errors.New("несумісні платформа, режим або видимість")
		}
		return nil
	case "official_api":
		if (platform != "instagram" && platform != "threads") || p.ProxyKey != "" || p.DeviceID != "" || p.AppPackage != "" {
			return errors.New("official_api підтримує лише instagram і threads без проксі та телефону")
		}
		// The Graph API has no private or draft posts.
		if p.Visibility != "public" {
			return errors.New("official_api публікує лише публічно")
		}
		return nil
	case "adb_android":
		if p.ProxyKey != "" {
			return errors.New("проксі доступний лише для публікації через браузер")
		}
		if (platform != "youtube" && platform != "tiktok" && platform != "instagram") || !ValidVisibility(platform, p.Visibility) {
			return errors.New("adb_android підтримує лише youtube, tiktok, instagram із валідною видимістю")
		}
		if !models.IsValidSafeID(p.DeviceID) {
			return errors.New("оберіть коректний device_id для режиму adb_android")
		}
		if p.AppPackage == "" {
			p.AppPackage = DefaultAppPackage(platform)
		}
		if !androidPackagePattern.MatchString(p.AppPackage) {
			return errors.New("некоректний Android app_package (напр. com.zhiliaoapp.musically)")
		}
		return nil
	default:
		return errors.New("невідомий режим публікації")
	}
}

const publisherQuery = `SELECT a.id,a.brand_id,a.platform,a.handle,a.execution_mode,a.proxy_id,a.adb_serial,
 a.profile_dir,a.account_status,a.warmup_started_at,a.warmup_days,a.cooldown_until,
 a.max_posts_per_day,a.posting_window_start,a.posting_window_end,a.cta_mode,a.cta_text_override,a.created_at,a.updated_at,
 CASE WHEN adb.device_id IS NOT NULL THEN 'adb_android'
  WHEN a.execution_mode='official_api' AND a.platform IN ('instagram','threads') THEN 'official_api' ELSE a.publish_mode END,
 coalesce(adb.device_id,''),coalesce(adb.app_package,''),a.proxy_env_key,a.default_visibility,a.session_status,
 a.health_status,a.last_error_screenshot,b.target_timezone,b.status
 FROM platform_accounts a JOIN brands b ON b.id=a.brand_id
 LEFT JOIN account_device_bindings adb ON adb.account_id=a.id`

func scanPublisher(row rowScanner) (p PublisherAccount, err error) {
	err = row.Scan(&p.ID, &p.BrandID, &p.Platform, &p.Handle, &p.ExecutionMode, &p.ProxyID, &p.ADBSerial,
		&p.ProfileDir, &p.AccountStatus, &p.WarmupStartedAt, &p.WarmupDays, &p.CooldownUntil,
		&p.MaxPostsPerDay, &p.PostingWindowStart, &p.PostingWindowEnd, &p.CTAMode, &p.CTATextOverride, &p.CreatedAt, &p.UpdatedAt,
		&p.Mode, &p.DeviceID, &p.AppPackage, &p.ProxyKey, &p.Visibility, &p.Session, &p.HealthStatus, &p.Screenshot, &p.Timezone, &p.BrandStatus)
	return p, err
}

func (s *Store) PublisherAccounts(ctx context.Context, brandID string) ([]PublisherAccount, error) {
	rows, err := s.reader.QueryContext(ctx, publisherQuery+` WHERE (?1='' OR a.brand_id=?1) ORDER BY a.brand_id,a.platform,a.created_at`, brandID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []PublisherAccount{}
	for rows.Next() {
		p, err := scanPublisher(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, p)
	}
	return items, rows.Err()
}

func (s *Store) PublisherAccount(ctx context.Context, id string) (PublisherAccount, error) {
	return scanPublisher(s.reader.QueryRowContext(ctx, publisherQuery+" WHERE a.id=?", id))
}

func (s *Store) ConfigurePublisher(ctx context.Context, id string, p PublisherSettings) error {
	if !models.IsValidSafeID(id) {
		return errors.New("invalid account ID")
	}
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		var platform, current string
		if err := c.QueryRowContext(ctx, "SELECT platform, proxy_env_key FROM platform_accounts WHERE id=?", id).Scan(&platform, &current); err != nil {
			return err
		}
		if err := p.Validate(platform); err != nil {
			return err
		}
		if err := usableProxy(ctx, c, p.ProxyKey, current); err != nil {
			return err
		}
		nowStr := FormatTime(time.Now())
		if p.Mode == "adb_android" {
			var devSerial string
			err := c.QueryRowContext(ctx, "SELECT serial FROM android_devices WHERE id=?", p.DeviceID).Scan(&devSerial)
			if errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("пристрій %q не знайдено", p.DeviceID)
			}
			if err != nil {
				return err
			}
			if _, err := c.ExecContext(ctx, `
INSERT INTO account_device_bindings(account_id, device_id, app_package, created_at, updated_at)
VALUES(?, ?, ?, ?, ?)
ON CONFLICT(account_id) DO UPDATE SET
	device_id=excluded.device_id,
	app_package=excluded.app_package,
	updated_at=excluded.updated_at`,
				id, p.DeviceID, p.AppPackage, nowStr, nowStr); err != nil {
				return err
			}
			_, err = c.ExecContext(ctx, `
UPDATE platform_accounts SET
	session_status=CASE WHEN account_status IN ('BANNED','COOLDOWN') THEN 'PAUSED' ELSE 'ACTIVE' END,
	execution_mode=CASE execution_mode WHEN 'official_api' THEN 'manual_outbox' ELSE execution_mode END,
	publish_mode='manual_outbox', proxy_env_key='', default_visibility=?, adb_serial=?, updated_at=?
WHERE id=?`, p.Visibility, devSerial, nowStr, id)
			return err
		}
		if _, err := c.ExecContext(ctx, "DELETE FROM account_device_bindings WHERE account_id=?", id); err != nil {
			return err
		}
		if p.Mode == "official_api" {
			if err := onlyOfficial(c.QueryRowContext(ctx, officialQuery, platform, id)); err != nil {
				return err
			}
			// The route is stored in execution_mode. There is no browser session to sign in to.
			_, err := c.ExecContext(ctx, `UPDATE platform_accounts SET
 session_status=CASE WHEN account_status IN ('BANNED','COOLDOWN') THEN 'PAUSED' ELSE 'ACTIVE' END,
 execution_mode='official_api',publish_mode='manual_outbox',proxy_env_key='',default_visibility=?,adb_serial=NULL,updated_at=?
 WHERE id=?`, p.Visibility, nowStr, id)
			return err
		}
		_, err := c.ExecContext(ctx, `UPDATE platform_accounts SET
 execution_mode=CASE execution_mode WHEN 'official_api' THEN 'manual_outbox' ELSE execution_mode END,
 session_status=CASE WHEN account_status IN ('BANNED','COOLDOWN') THEN 'PAUSED'
 WHEN publish_mode!=? OR proxy_env_key!=? THEN 'NEEDS_LOGIN' ELSE session_status END,
 publish_mode=?,proxy_env_key=?,default_visibility=?,adb_serial=NULL,profile_dir='data/profiles/'||id,updated_at=?
 WHERE id=?`, p.Mode, p.ProxyKey, p.Mode, p.ProxyKey, p.Visibility, nowStr, id)
		return err
	})
}

func (s *Store) SetSession(ctx context.Context, id, status, shot string) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error { return session(ctx, c, id, status, shot) })
}

func session(ctx context.Context, c *sql.Conn, id, status, shot string) error {
	var found string
	return c.QueryRowContext(ctx, `UPDATE platform_accounts SET session_status=CASE WHEN account_status IN ('BANNED','COOLDOWN')
 THEN 'PAUSED' ELSE ? END,last_error_screenshot=CASE WHEN ?='ACTION_REQUIRED' THEN ? ELSE last_error_screenshot END,updated_at=? WHERE id=? AND publish_mode='camoufox' RETURNING id`,
		status, status, shot, FormatTime(time.Now()), id).Scan(&found)
}

// FinishBrowser records the publication and the circuit breaker in a single transaction.
func (s *Store) FinishBrowser(ctx context.Context, id, account, state, link, shot, visibility, failure string, now time.Time) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		var code, reason, stamp any
		status := "ACTIVE"
		switch state {
		case "PUBLISHED", "DRAFT_UPLOADED":
			stamp = FormatTime(now)
		case "ACTION_REQUIRED":
			status = state
			code = failure
			reason = "Перевірте Studio перед повтором"
		default:
			return fmt.Errorf("invalid browser outcome")
		}
		var found string
		err := c.QueryRowContext(ctx, `UPDATE publications SET status=?,studio_visibility=?,post_url=NULLIF(?,''),published_at=?,error_code=?,error_reason=?,
 worker_boot_id=NULL,locked_at=NULL,next_retry_at=NULL,updated_at=?
 WHERE id=? AND account_id=? AND status='PUBLISHING' AND (commit_point_reached=1 OR ?='ACTION_REQUIRED') RETURNING id`,
			state, visibility, link, stamp, code, reason, FormatTime(now), id, account, state).Scan(&found)
		if err != nil {
			return err
		}
		return session(ctx, c, account, status, shot)
	})
}

// RecoverBrowser runs under stage_publish.lock. Never replay a browser submission after a crash.
func (s *Store) RecoverBrowser(ctx context.Context, now time.Time) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		stamp := FormatTime(now)
		if _, err := c.ExecContext(ctx, `UPDATE platform_accounts SET session_status='ACTION_REQUIRED',updated_at=?
 WHERE publish_mode='camoufox' AND id IN(SELECT account_id FROM publications WHERE status='PUBLISHING')`, stamp); err != nil {
			return err
		}
		_, err := c.ExecContext(ctx, `UPDATE publications SET status='ACTION_REQUIRED',error_code='NEEDS_HUMAN',
 error_reason='Перервано сесію Studio. Перевірте результат вручну',locked_at=NULL,worker_boot_id=NULL,updated_at=?
 WHERE status='PUBLISHING' AND account_id IN(SELECT id FROM platform_accounts WHERE publish_mode='camoufox')`, stamp)
		return err
	})
}
