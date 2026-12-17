package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ClaimDeviceBusy performs an atomic CAS ONLINE -> BUSY transition on android_devices.
func (s *Store) ClaimDeviceBusy(ctx context.Context, id string, now time.Time) (bool, error) {
	var claimed bool
	err := s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		var ret string
		qErr := conn.QueryRowContext(ctx,
			`UPDATE android_devices SET status='BUSY', updated_at=? WHERE id=? AND status='ONLINE' RETURNING id`,
			FormatTime(now), id).Scan(&ret)
		if errors.Is(qErr, sql.ErrNoRows) {
			return nil
		}
		if qErr != nil {
			return qErr
		}
		claimed = true
		return nil
	})
	return claimed, err
}

// ReleaseDeviceFromBusy transitions a BUSY device back to nextStatus with updated telemetry.
func (s *Store) ReleaseDeviceFromBusy(
	ctx context.Context,
	id, nextStatus, lastErr, shot string,
	battery *int,
	tempC *float64,
	now time.Time,
) error {
	if nextStatus != "ONLINE" && nextStatus != "OFFLINE" && nextStatus != "ACTION_REQUIRED" && nextStatus != "PAUSED" {
		return fmt.Errorf("неприпустимий статус звільнення пристрою %q", nextStatus)
	}
	return s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		_, err := conn.ExecContext(ctx, `
UPDATE android_devices
SET status = ?,
    last_error = ?,
    last_screenshot = COALESCE(NULLIF(?, ''), last_screenshot),
    battery_pct = COALESCE(?, battery_pct),
    temperature_c = COALESCE(?, temperature_c),
    updated_at = ?
WHERE id = ? AND status = 'BUSY'`,
			nextStatus, strings.TrimSpace(lastErr), strings.TrimSpace(shot), battery, tempC, FormatTime(now), id)
		return err
	})
}

// UpdateDeviceDump saves the latest calibration screenshot path and telemetry timestamp.
func (s *Store) UpdateDeviceDump(ctx context.Context, id, shotPath string, battery *int, tempC *float64, now time.Time) error {
	ts := FormatTime(now)
	return s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		_, err := conn.ExecContext(ctx, `
UPDATE android_devices
SET last_screenshot = COALESCE(NULLIF(?, ''), last_screenshot),
    battery_pct = COALESCE(?, battery_pct),
    temperature_c = COALESCE(?, temperature_c),
    last_seen_at = ?,
    updated_at = ?
WHERE id = ?`, strings.TrimSpace(shotPath), battery, tempC, ts, ts, id)
		return err
	})
}

// FinishAndroid atomically records publication, account session, and device state after ADB publishing.
func (s *Store) FinishAndroid(
	ctx context.Context,
	pubID, accountID, deviceID, state, link, shot, reason, visibility string,
	battery *int,
	tempC *float64,
	now time.Time,
) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		var code, errReason, stamp any
		accStatus := "ACTIVE"
		devStatus := "ONLINE"
		switch state {
		case "PUBLISHED", "DRAFT_UPLOADED":
			stamp = FormatTime(now)
			reason = ""
		case "ACTION_REQUIRED":
			accStatus = "ACTION_REQUIRED"
			devStatus = "ACTION_REQUIRED"
			code = "NEEDS_HUMAN"
			if strings.TrimSpace(reason) == "" {
				reason = "Потрібна перевірка додатку на пристрої Android"
			}
			errReason = strings.TrimSpace(reason)
		default:
			return fmt.Errorf("некоректний підсумок ADB-публікації %q", state)
		}

		ts := FormatTime(now)
		var found string
		err := c.QueryRowContext(ctx, `
UPDATE publications
SET status=?, studio_visibility=?, post_url=NULLIF(?,''), published_at=?, error_code=?, error_reason=?,
    worker_boot_id=NULL, locked_at=NULL, next_retry_at=NULL, updated_at=?
WHERE id=? AND account_id=? AND status='PUBLISHING' AND (commit_point_reached=1 OR ?='ACTION_REQUIRED')
RETURNING id`,
			state, visibility, link, stamp, code, errReason, ts, pubID, accountID, state).Scan(&found)
		if err != nil {
			return err
		}
		if _, err := c.ExecContext(ctx, `
UPDATE platform_accounts
SET session_status = CASE WHEN account_status IN ('BANNED','COOLDOWN') THEN 'PAUSED' ELSE ? END,
    last_error_screenshot = COALESCE(NULLIF(?, ''), last_error_screenshot),
    updated_at = ?
WHERE id = ?`, accStatus, strings.TrimSpace(shot), ts, accountID); err != nil {
			return err
		}
		_, err = c.ExecContext(ctx, `
UPDATE android_devices
SET status = CASE WHEN status = 'PAUSED' AND ? = 'ONLINE' THEN 'PAUSED' ELSE ? END,
    last_error = ?,
    last_screenshot = COALESCE(NULLIF(?, ''), last_screenshot),
    battery_pct = COALESCE(?, battery_pct),
    temperature_c = COALESCE(?, temperature_c),
    last_seen_at = ?,
    updated_at = ?
WHERE id = ?`, devStatus, devStatus, strings.TrimSpace(reason), strings.TrimSpace(shot), battery, tempC, ts, ts, deviceID)
		return err
	})
}

// DeferAndroid returns a slot that was never sent to SCHEDULED with a new attempt time.
// It reports false when the commit point was reached: such a post needs the operator.
func (s *Store) DeferAndroid(ctx context.Context, pubID, reason string, retryAt, now time.Time) (bool, error) {
	var ok bool
	err := s.WithWriteTx(ctx, func(c *sql.Conn) error {
		res, err := c.ExecContext(ctx, `
UPDATE publications
SET status='SCHEDULED', error_code=NULL, error_reason=?, next_retry_at=?, worker_boot_id=NULL, locked_at=NULL, updated_at=?
WHERE id=? AND status='PUBLISHING' AND commit_point_reached=0`,
			strings.TrimSpace(reason), FormatTime(retryAt), FormatTime(now), pubID)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		ok = n == 1
		return err
	})
	return ok, err
}

// DeviceChannels counts live channels of one platform on a phone. With several of them the
// adapter must see the right profile on the screen before it may publish.
func (s *Store) DeviceChannels(ctx context.Context, deviceID, platform string) (int, error) {
	var n int
	err := s.reader.QueryRowContext(ctx, `SELECT count(*) FROM account_device_bindings b
JOIN platform_accounts a ON a.id=b.account_id
WHERE b.device_id=? AND a.platform=? AND a.account_status!='BANNED'`, deviceID, platform).Scan(&n)
	return n, err
}

// RecoverAndroid runs under factory.lock and marks crashed ADB publishing jobs as ACTION_REQUIRED.
func (s *Store) RecoverAndroid(ctx context.Context, now time.Time) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		stamp := FormatTime(now)
		if _, err := c.ExecContext(ctx, `
UPDATE android_devices
SET status='ACTION_REQUIRED',
    last_error='Перервано ADB-сесію. Перевірте додаток на пристрої вручну',
    updated_at=?
WHERE id IN (
    SELECT adb.device_id
    FROM account_device_bindings adb
    JOIN publications p ON p.account_id = adb.account_id
    WHERE p.status = 'PUBLISHING'
)`, stamp); err != nil {
			return err
		}
		if _, err := c.ExecContext(ctx, `
UPDATE android_devices SET status='ONLINE', updated_at=? WHERE status='BUSY'`, stamp); err != nil {
			return err
		}
		if _, err := c.ExecContext(ctx, `
UPDATE platform_accounts
SET session_status='ACTION_REQUIRED', updated_at=?
WHERE id IN (
    SELECT adb.account_id
    FROM account_device_bindings adb
    JOIN publications p ON p.account_id = adb.account_id
    WHERE p.status = 'PUBLISHING'
)`, stamp); err != nil {
			return err
		}
		_, err := c.ExecContext(ctx, `
UPDATE publications
SET status='ACTION_REQUIRED', error_code='NEEDS_HUMAN',
    error_reason='Перервано ADB-сесію. Перевірте додаток на пристрої вручну',
    locked_at=NULL, worker_boot_id=NULL, updated_at=?
WHERE status='PUBLISHING' AND account_id IN (SELECT account_id FROM account_device_bindings)`, stamp)
		return err
	})
}
