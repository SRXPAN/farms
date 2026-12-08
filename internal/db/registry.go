package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"farms/internal/models"
)

var (
	validPlatforms = []string{"youtube", "tiktok", "instagram", "facebook", "threads", "x"}
	validExecModes = []string{"manual_outbox", "browser", "android", "official_api"}
	validCTAModes  = []string{"bio_link", "dm_keyword", "search_phrase", "pinned_comment", "link_sticker", "none"}
)

// Brand represents a persona/brand row in the brands table.
type Brand struct {
	ID             string `json:"id"`
	Slug           string `json:"slug"`
	Name           string `json:"name"`
	Niche          string `json:"niche"`
	Language       string `json:"language"`
	MarketCountry  string `json:"market_country"`
	TargetTimezone string `json:"target_timezone"`
	PersonaPrompt  string `json:"persona_prompt"`
	VoiceID        string `json:"voice_id"`
	TemplateID     string `json:"template_id"`
	OfferURL       string `json:"offer_url"`
	UTMCampaign    string `json:"utm_campaign"`
	CTAText        string `json:"cta_text"`
	AutoApprove    bool   `json:"auto_approve"`
	Status         string `json:"status"`
	CreatedAt      string `json:"created_at"`
	UpdatedAt      string `json:"updated_at"`
}

// PlatformAccount represents one social media account linked to a Brand.
type PlatformAccount struct {
	ID                 string  `json:"id"`
	BrandID            string  `json:"brand_id"`
	Platform           string  `json:"platform"`
	Handle             string  `json:"handle"`
	ExecutionMode      string  `json:"execution_mode"`
	ProxyID            *string `json:"proxy_id,omitempty"`
	ADBSerial          *string `json:"adb_serial,omitempty"`
	ProfileDir         string  `json:"profile_dir"`
	AccountStatus      string  `json:"account_status"`
	WarmupStartedAt    *string `json:"warmup_started_at,omitempty"`
	WarmupDays         int     `json:"warmup_days"`
	CooldownUntil      *string `json:"cooldown_until,omitempty"`
	MaxPostsPerDay     int     `json:"max_posts_per_day"`
	PostingWindowStart string  `json:"posting_window_start"`
	PostingWindowEnd   string  `json:"posting_window_end"`
	CTAMode            string  `json:"cta_mode"`
	CTATextOverride    *string `json:"cta_text_override,omitempty"`
	CreatedAt          string  `json:"created_at"`
	UpdatedAt          string  `json:"updated_at"`
}

// CreateBrand validates and inserts a new brand into SQLite.
func (s *Store) CreateBrand(ctx context.Context, b Brand, now time.Time) (Brand, error) {
	b.Slug = strings.TrimSpace(b.Slug)
	b.ID = strings.TrimSpace(b.ID)
	if b.ID == "" {
		b.ID = "brand_" + b.Slug
	}
	if !models.IsValidSafeID(b.Slug) || !models.IsValidSafeID(b.ID) {
		return Brand{}, fmt.Errorf("id та slug бренду мають відповідати ^[a-z0-9_-]{1,64}$")
	}
	b.Name = strings.TrimSpace(b.Name)
	b.Niche = strings.TrimSpace(b.Niche)
	b.Language = strings.TrimSpace(b.Language)
	b.MarketCountry = strings.ToUpper(strings.TrimSpace(b.MarketCountry))
	if b.Name == "" || b.Niche == "" || b.Language == "" || b.MarketCountry == "" {
		return Brand{}, errors.New("поля name, niche, language, market_country обов'язкові")
	}
	if strings.TrimSpace(b.TargetTimezone) == "" {
		b.TargetTimezone = "UTC"
	}
	if _, err := time.LoadLocation(b.TargetTimezone); err != nil {
		return Brand{}, fmt.Errorf("невідома таймзона %q: %w", b.TargetTimezone, err)
	}
	if strings.TrimSpace(b.TemplateID) == "" {
		b.TemplateID = "default"
	}
	if strings.TrimSpace(b.Status) == "" {
		b.Status = "ACTIVE"
	}

	ts := FormatTime(now)
	b.CreatedAt = ts
	b.UpdatedAt = ts
	autoApp := 0
	if b.AutoApprove {
		autoApp = 1
	}

	err := s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		const q = `
INSERT INTO brands(
    id, slug, name, niche, language, market_country, target_timezone,
    persona_prompt, voice_id, template_id, offer_url, utm_campaign, cta_text,
    auto_approve, status, created_at, updated_at
) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
		_, err := conn.ExecContext(
			ctx, q,
			b.ID, b.Slug, b.Name, b.Niche, b.Language, b.MarketCountry, b.TargetTimezone,
			b.PersonaPrompt, b.VoiceID, b.TemplateID, b.OfferURL, b.UTMCampaign, b.CTAText,
			autoApp, b.Status, b.CreatedAt, b.UpdatedAt,
		)
		return err
	})
	return b, err
}

// ListBrands returns all brands ordered by creation time and ID.
func (s *Store) ListBrands(ctx context.Context) ([]Brand, error) {
	const q = `
SELECT id, slug, name, niche, language, market_country, target_timezone,
       persona_prompt, voice_id, template_id, offer_url, utm_campaign, cta_text,
       auto_approve, status, created_at, updated_at
FROM brands
ORDER BY created_at ASC, id ASC`

	rows, err := s.reader.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Brand
	for rows.Next() {
		var b Brand
		var autoApp int
		if err := rows.Scan(
			&b.ID, &b.Slug, &b.Name, &b.Niche, &b.Language, &b.MarketCountry, &b.TargetTimezone,
			&b.PersonaPrompt, &b.VoiceID, &b.TemplateID, &b.OfferURL, &b.UTMCampaign, &b.CTAText,
			&autoApp, &b.Status, &b.CreatedAt, &b.UpdatedAt,
		); err != nil {
			return nil, err
		}
		b.AutoApprove = autoApp == 1
		out = append(out, b)
	}
	return out, rows.Err()
}

// SetBrandStatus updates a brand's status (ACTIVE, PAUSED, ARCHIVED) by id or slug.
func (s *Store) SetBrandStatus(ctx context.Context, idOrSlug, status string, now time.Time) error {
	ts := FormatTime(now)
	return s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		var id string
		err := conn.QueryRowContext(
			ctx,
			"UPDATE brands SET status = ?, updated_at = ? WHERE id = ? OR slug = ? RETURNING id",
			status, ts, idOrSlug, idOrSlug,
		).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("бренд %q не знайдено", idOrSlug)
		}
		return err
	})
}

// CreateAccount validates and registers a platform_account, rebinding orphaned SCHEDULED
// publications from any previously BANNED account on the same (brand_id, platform).
func (s *Store) CreateAccount(ctx context.Context, a PlatformAccount, now time.Time) (PlatformAccount, error) {
	a.BrandID = strings.TrimSpace(a.BrandID)
	a.Platform = strings.ToLower(strings.TrimSpace(a.Platform))
	a.Handle = strings.TrimSpace(a.Handle)
	a.ID = strings.TrimSpace(a.ID)
	if a.ID == "" {
		a.ID = defaultAccountID(a.BrandID, a.Platform, now)
	}
	if !models.IsValidSafeID(a.ID) || !models.IsValidSafeID(a.BrandID) {
		return PlatformAccount{}, fmt.Errorf("id та brand_id акаунту мають відповідати ^[a-z0-9_-]{1,64}$")
	}
	if !slices.Contains(validPlatforms, a.Platform) {
		return PlatformAccount{}, fmt.Errorf("непідтримувана платформа %q", a.Platform)
	}
	if a.Handle == "" {
		return PlatformAccount{}, errors.New("handle акаунту не може бути порожнім")
	}
	if strings.TrimSpace(a.ExecutionMode) == "" {
		a.ExecutionMode = "manual_outbox"
	}
	if !slices.Contains(validExecModes, a.ExecutionMode) {
		return PlatformAccount{}, fmt.Errorf("некоректний execution_mode %q", a.ExecutionMode)
	}
	if strings.TrimSpace(a.CTAMode) == "" {
		a.CTAMode = "none"
	}
	if !slices.Contains(validCTAModes, a.CTAMode) {
		return PlatformAccount{}, fmt.Errorf("некоректний cta_mode %q", a.CTAMode)
	}
	if a.MaxPostsPerDay <= 0 {
		a.MaxPostsPerDay = 2
	}
	if a.WarmupDays == 0 {
		a.WarmupDays = 4
	}
	if strings.TrimSpace(a.PostingWindowStart) == "" {
		a.PostingWindowStart = "09:00"
	}
	if strings.TrimSpace(a.PostingWindowEnd) == "" {
		a.PostingWindowEnd = "21:00"
	}
	if !isValidHHMM(a.PostingWindowStart) || !isValidHHMM(a.PostingWindowEnd) {
		return PlatformAccount{}, errors.New("posting_window_start та posting_window_end мають бути у форматі HH:MM")
	}
	if strings.TrimSpace(a.AccountStatus) == "" {
		if a.ExecutionMode == "manual_outbox" {
			a.AccountStatus = string(models.AccountActive)
		} else {
			a.AccountStatus = string(models.AccountNew)
		}
	}
	if a.ProfileDir == "" && a.ExecutionMode == "browser" {
		a.ProfileDir = "data/browser_profiles/" + a.ID
	}

	ts := FormatTime(now)
	a.CreatedAt = ts
	a.UpdatedAt = ts

	err := s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		const q = `
INSERT INTO platform_accounts(
    id, brand_id, platform, handle, execution_mode, proxy_id, adb_serial,
    profile_dir, account_status, warmup_started_at, warmup_days, cooldown_until,
    max_posts_per_day, posting_window_start, posting_window_end, cta_mode,
    cta_text_override, created_at, updated_at
) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
		if _, err := conn.ExecContext(
			ctx, q,
			a.ID, a.BrandID, a.Platform, a.Handle, a.ExecutionMode, a.ProxyID, a.ADBSerial,
			a.ProfileDir, a.AccountStatus, a.WarmupStartedAt, a.WarmupDays, a.CooldownUntil,
			a.MaxPostsPerDay, a.PostingWindowStart, a.PostingWindowEnd, a.CTAMode,
			a.CTATextOverride, a.CreatedAt, a.UpdatedAt,
		); err != nil {
			return err
		}

		if a.AccountStatus == string(models.AccountActive) {
			const rebindQ = `
UPDATE publications
SET account_id = ?, updated_at = ?
WHERE status = 'SCHEDULED' AND platform = ?
  AND account_id IN (
      SELECT id FROM platform_accounts
      WHERE brand_id = ? AND platform = ? AND account_status = 'BANNED'
  )`
			if _, err := conn.ExecContext(ctx, rebindQ, a.ID, ts, a.Platform, a.BrandID, a.Platform); err != nil {
				return err
			}
		}
		return nil
	})
	return a, err
}

// ListAccounts returns platform accounts, optionally filtered by brandID.
func (s *Store) ListAccounts(ctx context.Context, brandID string) ([]PlatformAccount, error) {
	baseQ := `
SELECT id, brand_id, platform, handle, execution_mode, proxy_id, adb_serial,
       profile_dir, account_status, warmup_started_at, warmup_days, cooldown_until,
       max_posts_per_day, posting_window_start, posting_window_end, cta_mode,
       cta_text_override, created_at, updated_at
FROM platform_accounts`
	var args []any
	if strings.TrimSpace(brandID) != "" {
		baseQ += " WHERE brand_id = ?"
		args = append(args, brandID)
	}
	baseQ += " ORDER BY brand_id ASC, platform ASC, created_at ASC"

	rows, err := s.reader.QueryContext(ctx, baseQ, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []PlatformAccount
	for rows.Next() {
		var a PlatformAccount
		if err := rows.Scan(
			&a.ID, &a.BrandID, &a.Platform, &a.Handle, &a.ExecutionMode, &a.ProxyID, &a.ADBSerial,
			&a.ProfileDir, &a.AccountStatus, &a.WarmupStartedAt, &a.WarmupDays, &a.CooldownUntil,
			&a.MaxPostsPerDay, &a.PostingWindowStart, &a.PostingWindowEnd, &a.CTAMode,
			&a.CTATextOverride, &a.CreatedAt, &a.UpdatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// SetAccountAction executes pause, resume, or ban on a platform_account.
// Banning an account rebinds its SCHEDULED publications to an existing ACTIVE replacement if present.
func (s *Store) SetAccountAction(ctx context.Context, accountID, action string, now time.Time) (string, int, error) {
	ts := FormatTime(now)
	var newStatus string
	var rebound int

	err := s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		var brandID, platform, curStatus string
		err := conn.QueryRowContext(
			ctx,
			"SELECT brand_id, platform, account_status FROM platform_accounts WHERE id = ?",
			accountID,
		).Scan(&brandID, &platform, &curStatus)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("акаунт %q не знайдено", accountID)
		}
		if err != nil {
			return err
		}

		var cooldownUntil any
		switch action {
		case "pause":
			if !models.CanTransitionAccount(models.AccountStatus(curStatus), models.AccountCooldown) {
				return fmt.Errorf("неможливо поставити на паузу акаунт зі статусом %s", curStatus)
			}
			newStatus = string(models.AccountCooldown)
			cooldownUntil = "9999-12-31T23:59:59.000Z"
		case "resume":
			if !models.CanTransitionAccount(models.AccountStatus(curStatus), models.AccountActive) {
				return fmt.Errorf("неможливо відновити акаунт зі статусом %s", curStatus)
			}
			newStatus = string(models.AccountActive)
			cooldownUntil = nil
		case "ban":
			if !models.CanTransitionAccount(models.AccountStatus(curStatus), models.AccountBanned) {
				return fmt.Errorf("акаунт уже у статусі %s", curStatus)
			}
			newStatus = string(models.AccountBanned)
			cooldownUntil = nil
		default:
			return fmt.Errorf("невідома дія %q (очікується pause|resume|ban)", action)
		}

		if _, err := conn.ExecContext(
			ctx,
			"UPDATE platform_accounts SET account_status = ?, cooldown_until = ?, updated_at = ? WHERE id = ?",
			newStatus, cooldownUntil, ts, accountID,
		); err != nil {
			return err
		}

		if action == "ban" {
			var replacementID string
			repErr := conn.QueryRowContext(
				ctx,
				"SELECT id FROM platform_accounts WHERE brand_id = ? AND platform = ? AND account_status = 'ACTIVE' AND id != ? LIMIT 1",
				brandID, platform, accountID,
			).Scan(&replacementID)
			if repErr == nil {
				res, uErr := conn.ExecContext(
					ctx,
					"UPDATE publications SET account_id = ?, updated_at = ? WHERE account_id = ? AND status = 'SCHEDULED'",
					replacementID, ts, accountID,
				)
				if uErr != nil {
					return uErr
				}
				n, _ := res.RowsAffected()
				rebound = int(n)
			} else if !errors.Is(repErr, sql.ErrNoRows) {
				return repErr
			}
		}
		return nil
	})
	return newStatus, rebound, err
}

func defaultAccountID(brandID, platform string, now time.Time) string {
	base := strings.TrimPrefix(brandID, "brand_")
	if len(base) > 36 {
		base = base[:36]
	}
	return fmt.Sprintf("acc_%s_%s_%05d", base, platform, now.UnixNano()%100000)
}

func isValidHHMM(v string) bool {
	if len(v) != 5 || v[2] != ':' {
		return false
	}
	hh, err1 := strconv.Atoi(v[:2])
	mm, err2 := strconv.Atoi(v[3:])
	return err1 == nil && err2 == nil && hh >= 0 && hh <= 23 && mm >= 0 && mm <= 59
}
