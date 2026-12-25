package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"farms/internal/models"
)

// BanRecovery is the owner's one-screen form after a ban. Empty fields keep the current value.
type BanRecovery struct {
	Action       string `json:"action"` // mark_banned | recover
	Reason       string `json:"reason"`
	NewProxyKey  string `json:"new_proxy_key"`
	BurnOldProxy bool   `json:"burn_old_proxy"`
	NewHandle    string `json:"new_handle"`
	NewRegion    string `json:"new_region"`
	NewBrandID   string `json:"new_brand_id"`
	ResetWarmup  bool   `json:"reset_warmup"`
}

// BanRecoveryResult reports what the form changed.
type BanRecoveryResult struct {
	Passport    ChannelPassport `json:"passport"`
	Waiting     int             `json:"waiting"`      // scheduled publications kept on the channel
	NeedsReview int             `json:"needs_review"` // publications that no longer fit the new brand or region
	BurnedProxy string          `json:"burned_proxy"`
}

type banTarget struct {
	brand, platform, handle, region, status, mode, device, proxy string
}

func readBanTarget(ctx context.Context, c *sql.Conn, id string) (banTarget, error) {
	var t banTarget
	err := c.QueryRowContext(ctx, `SELECT a.brand_id, a.platform, a.handle, coalesce(a.region_code,''), a.account_status,
 CASE WHEN adb.device_id IS NOT NULL THEN 'adb_android'
      WHEN a.execution_mode='official_api' AND a.platform IN ('instagram','threads') THEN 'official_api'
      ELSE a.publish_mode END,
 coalesce(adb.device_id,''), CASE WHEN adb.device_id IS NOT NULL THEN coalesce(d.proxy_env_key,'') ELSE a.proxy_env_key END
 FROM platform_accounts a LEFT JOIN account_device_bindings adb ON adb.account_id=a.id
 LEFT JOIN android_devices d ON d.id=adb.device_id WHERE a.id=?`, id).
		Scan(&t.brand, &t.platform, &t.handle, &t.region, &t.status, &t.mode, &t.device, &t.proxy)
	if errors.Is(err, sql.ErrNoRows) {
		err = fmt.Errorf("канал %q не знайдено", id)
	}
	return t, err
}

func banReason(r string) (string, error) {
	r = strings.TrimSpace(r)
	if utf8.RuneCountInString(r) > 200 {
		return "", errors.New("причина — до 200 символів")
	}
	return r, nil
}

// markBanned stops the channel without moving its content: scheduled publications stay on it and
// wait, because they belong to its brand and region and must not leak to another phone.
func markBanned(ctx context.Context, c *sql.Conn, id string, t banTarget, reason string, now time.Time) (int, error) {
	ts := FormatTime(now)
	if t.status != "BANNED" {
		if _, err := c.ExecContext(ctx, `UPDATE platform_accounts SET account_status='BANNED', banned_at=?, banned_reason=?,
 cooldown_until=NULL, updated_at=? WHERE id=?`, ts, reason, ts, id); err != nil {
			return 0, err
		}
	} else if _, err := c.ExecContext(ctx, `UPDATE platform_accounts SET banned_reason=?, updated_at=? WHERE id=?`, reason, ts, id); err != nil {
		return 0, err
	}
	var waiting int
	if err := c.QueryRowContext(ctx, `SELECT count(*) FROM publications WHERE account_id=? AND status='SCHEDULED'`, id).Scan(&waiting); err != nil {
		return 0, err
	}
	if t.status == "BANNED" {
		return waiting, nil
	}
	msg := fmt.Sprintf("Канал %s %s позначено як заблокований", t.platform, at(t.handle))
	if reason != "" {
		msg += ": " + reason
	}
	if waiting > 0 {
		msg += fmt.Sprintf(". На паузі %d публікацій", waiting)
	}
	return waiting, recordChannelEvent(ctx, c, id, "ban", "", msg, now)
}

// MarkChannelBanned records a ban. Publishing on the channel stops; nothing is moved or deleted.
func (s *Store) MarkChannelBanned(ctx context.Context, id, reason string, now time.Time) (BanRecoveryResult, error) {
	if !models.IsValidSafeID(id) {
		return BanRecoveryResult{}, errors.New("некоректний ID каналу")
	}
	reason, err := banReason(reason)
	if err != nil {
		return BanRecoveryResult{}, err
	}
	var res BanRecoveryResult
	err = s.WithWriteTx(ctx, func(c *sql.Conn) error {
		t, err := readBanTarget(ctx, c, id)
		if err != nil {
			return err
		}
		if res.Waiting, err = markBanned(ctx, c, id, t, reason, now); err != nil {
			return err
		}
		res.Passport, err = readPassport(ctx, c, id)
		return err
	})
	return res, err
}

// RecoverChannel applies the owner's replacement in one transaction: new proxy (the old one may be
// burned), new handle, optionally a new region or brand, warmup from day 1 or straight to active.
// The ban is lifted at the end; publications that no longer fit the passport wait for review.
func (s *Store) RecoverChannel(ctx context.Context, id string, r BanRecovery, now time.Time) (BanRecoveryResult, error) {
	if !models.IsValidSafeID(id) {
		return BanRecoveryResult{}, errors.New("некоректний ID каналу")
	}
	reason, err := banReason(r.Reason)
	if err != nil {
		return BanRecoveryResult{}, err
	}
	r.NewProxyKey, r.NewHandle = strings.TrimSpace(r.NewProxyKey), strings.TrimSpace(r.NewHandle)
	r.NewBrandID = strings.TrimSpace(r.NewBrandID)
	if r.NewProxyKey != "" && !ValidProxyKey(r.NewProxyKey) {
		return BanRecoveryResult{}, errors.New("очікується назва PROXY_… без URL або пароля")
	}
	if utf8.RuneCountInString(r.NewHandle) > 100 {
		return BanRecoveryResult{}, errors.New("нік — до 100 символів")
	}
	region, err := normalizeRegion(r.NewRegion)
	if err != nil {
		return BanRecoveryResult{}, err
	}
	var res BanRecoveryResult
	err = s.WithWriteTx(ctx, func(c *sql.Conn) error {
		t, err := readBanTarget(ctx, c, id)
		if err != nil {
			return err
		}
		var busy bool
		if err := c.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM publications WHERE account_id=? AND status='PUBLISHING')`, id).
			Scan(&busy); err != nil || busy {
			return errors.Join(err, errorIf(busy, "канал зараз публікує ролик: дочекайтеся завершення"))
		}
		if err := checkRecoveryProxy(ctx, c, t, r); err != nil {
			return err
		}
		if r.NewBrandID != "" && r.NewBrandID != t.brand {
			var ok bool
			if err := c.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM brands WHERE id=? AND status='ACTIVE')`, r.NewBrandID).
				Scan(&ok); err != nil || !ok {
				return errors.Join(err, errorIf(!ok, "бренд не знайдено або він не активний"))
			}
		}
		if t.status == "BANNED" {
			if res.Waiting, err = markBanned(ctx, c, id, t, reason, now); err != nil {
				return err
			}
		}
		if res.BurnedProxy, err = replaceProxy(ctx, c, id, t, r, now); err != nil {
			return err
		}
		if err := liftBan(ctx, c, id, t, r, region, now); err != nil {
			return err
		}
		moved := (r.NewBrandID != "" && r.NewBrandID != t.brand) || (region != "" && region != t.region)
		if res.NeedsReview, err = reviewMisfits(ctx, c, id, moved, now); err != nil {
			return err
		}
		if res.Passport, err = readPassport(ctx, c, id); err != nil {
			return err
		}
		return recordChannelEvent(ctx, c, id, "recovery", "", recoverySummary(t, r, res), now)
	})
	return res, err
}

// at formats a handle with exactly one leading @, whichever way it was stored.
func at(handle string) string { return "@" + strings.TrimPrefix(handle, "@") }

func errorIf(cond bool, msg string) error {
	if cond {
		return errors.New(msg)
	}
	return nil
}

func checkRecoveryProxy(ctx context.Context, c *sql.Conn, t banTarget, r BanRecovery) error {
	if r.NewProxyKey == "" {
		return nil
	}
	if t.mode != "camoufox" && t.mode != "adb_android" {
		return errors.New("проксі використовують лише Studio (Camoufox) і телефон: змініть спосіб доставки каналу")
	}
	if r.BurnOldProxy && r.NewProxyKey == t.proxy {
		return errors.New("новий проксі збігається зі старим, який позначається спаленим")
	}
	st, err := proxyStatus(ctx, c, r.NewProxyKey)
	if err != nil {
		return err
	}
	if st != ProxyActive {
		return fmt.Errorf("проксі %s позначено як %s: оберіть інший або поверніть його в роботу", r.NewProxyKey,
			map[string]string{ProxyBurned: "спалений", ProxyDisabled: "вимкнений"}[st])
	}
	return nil
}

// replaceProxy moves the channel (or its phone, shared by the phone's channels) to the new key and
// burns the old key when asked, so it is never handed to a new account by accident.
func replaceProxy(ctx context.Context, c *sql.Conn, id string, t banTarget, r BanRecovery, now time.Time) (string, error) {
	ts := FormatTime(now)
	if r.NewProxyKey != "" && r.NewProxyKey != t.proxy {
		q := `UPDATE platform_accounts SET proxy_env_key=?, updated_at=? WHERE id=?`
		target := id
		if t.device != "" {
			q, target = `UPDATE android_devices SET proxy_env_key=?, updated_at=? WHERE id=?`, t.device
		}
		if _, err := c.ExecContext(ctx, q, r.NewProxyKey, ts, target); err != nil {
			return "", err
		}
	}
	if !r.BurnOldProxy || t.proxy == "" || t.proxy == r.NewProxyKey {
		return "", nil
	}
	why := fmt.Sprintf("Канал %s %s заблоковано %s", t.platform, at(t.handle), now.UTC().Format("2006-01-02"))
	if err := setProxyStatus(ctx, c, t.proxy, ProxyBurned, why, now); err != nil {
		return "", err
	}
	return t.proxy, recordChannelEvent(ctx, c, id, "proxy_burned", t.proxy, "Проксі "+t.proxy+" позначено як спалений", now)
}

// liftBan writes the new passport. A new account (new handle, or any recovery after a ban) starts
// clean and must sign in; a plain proxy change on a working channel keeps its session and status.
func liftBan(ctx context.Context, c *sql.Conn, id string, t banTarget, r BanRecovery, region string, now time.Time) error {
	ts := FormatTime(now)
	handle, brand := t.handle, t.brand
	if r.NewHandle != "" {
		handle = r.NewHandle
	}
	if r.NewBrandID != "" {
		brand = r.NewBrandID
	}
	var taken bool
	if err := c.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM platform_accounts WHERE platform=? AND handle=? AND id!=?)`,
		t.platform, handle, id).Scan(&taken); err != nil || taken {
		return errors.Join(err, errorIf(taken, "нік "+at(handle)+" уже зайнятий іншим каналом цієї платформи"))
	}
	banned := t.status == "BANNED"
	fresh := banned || handle != t.handle
	status, warmStart := t.status, any(nil)
	if banned {
		status = "ACTIVE"
	}
	if r.ResetWarmup {
		status, warmStart = "WARMING_UP", ts
	}
	if _, err := c.ExecContext(ctx, `UPDATE platform_accounts SET handle=?1, brand_id=?2,
 region_code=CASE WHEN ?3='' THEN region_code ELSE ?3 END, account_status=?4,
 warmup_started_at=CASE WHEN ?5 IS NULL THEN warmup_started_at ELSE ?5 END,
 cooldown_until=CASE WHEN account_status='BANNED' THEN NULL ELSE cooldown_until END,
 banned_at=NULL, banned_reason='', updated_at=?6 WHERE id=?7`, handle, brand, region, status, warmStart, ts, id); err != nil {
		return err
	}
	if fresh {
		// Shield history and the error screenshot belonged to the old account. The trigger of 0003
		// pauses the session on a status change; a new account must sign in again.
		if _, err := c.ExecContext(ctx, `UPDATE platform_accounts SET health_status='HEALTHY', zero_view_streak=0,
 shield_until=NULL, shield_reason='NO_DATA', reach_baseline=NULL, reach_threshold=NULL, last_error_screenshot='',
 session_status=CASE WHEN ?1 IN ('camoufox','adb_android') THEN 'NEEDS_LOGIN' WHEN ?1='official_api' THEN 'ACTIVE'
 ELSE session_status END WHERE id=?2`, t.mode, id); err != nil {
			return err
		}
	}
	switch {
	case r.ResetWarmup:
		_, err := c.ExecContext(ctx, `UPDATE platform_accounts SET mission='warmup', priority=4 WHERE id=?`, id)
		return err
	case banned:
		return recomputeMission(ctx, c, id, now)
	}
	return nil
}

// reviewMisfits sends the channel's scheduled publications to manual review when the owner moved it
// to another brand or region: they were made for the old audience and must not publish on the new one.
func reviewMisfits(ctx context.Context, c *sql.Conn, id string, moved bool, now time.Time) (int, error) {
	if !moved {
		return 0, nil
	}
	res, err := c.ExecContext(ctx, `UPDATE publications SET status='ACTION_REQUIRED', error_code='NEEDS_HUMAN',
 error_reason='Паспорт каналу змінено: ролик зроблено для попереднього бренду або регіону', worker_boot_id=NULL,
 locked_at=NULL, next_retry_at=NULL, updated_at=? WHERE account_id=? AND status='SCHEDULED'`, FormatTime(now), id)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

func recoverySummary(t banTarget, r BanRecovery, res BanRecoveryResult) string {
	parts := []string{"Паспорт змінено"}
	if t.status == "BANNED" {
		parts[0] = "Канал відновлено після бану"
	}
	if r.NewHandle != "" && r.NewHandle != t.handle {
		parts = append(parts, "новий нік "+at(r.NewHandle))
	}
	if r.NewProxyKey != "" && r.NewProxyKey != t.proxy {
		parts = append(parts, "проксі "+r.NewProxyKey)
	}
	if res.BurnedProxy != "" {
		parts = append(parts, "старий "+res.BurnedProxy+" спалено")
	}
	if r.NewBrandID != "" && r.NewBrandID != t.brand {
		parts = append(parts, "бренд змінено")
	}
	if r.NewRegion != "" {
		parts = append(parts, "ГЕО "+strings.ToUpper(r.NewRegion))
	}
	if r.ResetWarmup {
		parts = append(parts, "прогрів з дня 1")
	}
	if res.NeedsReview > 0 {
		parts = append(parts, fmt.Sprintf("%d публікацій на перевірку", res.NeedsReview))
	}
	return strings.Join(parts, " · ")
}
