package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// GuardVerdict is the isolation guard's answer for one publication right before it is published or
// exported. Allow=false with Hold=true means "wait" (the row stays SCHEDULED); Allow=false with
// Hold=false means the job was rejected and moved to manual review.
type GuardVerdict struct {
	Allow  bool   `json:"allow"`
	Hold   bool   `json:"hold"`
	Reason string `json:"reason"`
}

// guardFacts is what the guard reads about a publication, its video and its channel.
type guardFacts struct {
	status, account, accountBrand, accountStatus string
	variantBrand, variantLang, brandLang, proxy  string
	variantCampaign, campaignChannel             string
	inTargets                                    bool
}

// The effective proxy of a channel is its phone's key when the channel is bound to a phone.
const guardFactsSQL = `SELECT p.status, a.id, a.brand_id, a.account_status, v.brand_id, coalesce(v.language,''),
 coalesce(ab.language,''),
 CASE WHEN adb.device_id IS NOT NULL THEN coalesce(d.proxy_env_key,'') ELSE coalesce(a.proxy_env_key,'') END,
 coalesce(v.campaign_id,''),
 coalesce((SELECT cc.channel_id FROM channel_campaigns cc WHERE cc.id=v.campaign_id),''),
 CASE WHEN v.geo_targets IS NULL THEN 1
      WHEN json_valid(v.geo_targets) THEN EXISTS(SELECT 1 FROM json_each(v.geo_targets) j WHERE j.value=a.id)
      ELSE 0 END
FROM publications p JOIN platform_accounts a ON a.id=p.account_id JOIN variants v ON v.id=p.variant_id
JOIN brands ab ON ab.id=a.brand_id
LEFT JOIN account_device_bindings adb ON adb.account_id=a.id LEFT JOIN android_devices d ON d.id=adb.device_id
WHERE p.id=?`

func readGuardFacts(ctx context.Context, q studioReader, pubID string) (guardFacts, error) {
	var f guardFacts
	err := q.QueryRowContext(ctx, guardFactsSQL, pubID).Scan(&f.status, &f.account, &f.accountBrand, &f.accountStatus,
		&f.variantBrand, &f.variantLang, &f.brandLang, &f.proxy, &f.variantCampaign, &f.campaignChannel, &f.inTargets)
	if errors.Is(err, sql.ErrNoRows) {
		err = fmt.Errorf("публікацію %q не знайдено", pubID)
	}
	return f, err
}

// primaryLang is the primary subtag of a language tag: "en-GB" -> "en".
func primaryLang(tag string) string {
	tag = strings.ToLower(strings.TrimSpace(tag))
	if i := strings.IndexAny(tag, "-_"); i >= 0 {
		tag = tag[:i]
	}
	return tag
}

// rejectReason names a hard isolation breach: the video was made for another brand, language or
// set of target channels. "" means no breach.
func (f guardFacts) rejectReason() string {
	const tail = ": публікацію зупинено до перевірки"
	vl, bl := primaryLang(f.variantLang), primaryLang(f.brandLang)
	switch {
	case f.variantBrand != f.accountBrand:
		return "Ролик зроблено для іншого бренду, ніж бренд каналу" + tail
	case f.variantCampaign != "" && f.campaignChannel != f.account:
		return "Ролик створено під замовлення іншого каналу" + tail
	case vl != "" && bl != "" && vl != bl:
		return fmt.Sprintf("Мова ролика (%s) не збігається з мовою бренду каналу (%s)%s", f.variantLang, f.brandLang, tail)
	case !f.inTargets:
		return "Канал не входить до цільових каналів ролика (GeoROI)" + tail
	}
	return ""
}

// verdict applies the rules in order: rejects first, then holds.
func (f guardFacts) verdict(proxyState string) GuardVerdict {
	if why := f.rejectReason(); why != "" {
		return GuardVerdict{Reason: why}
	}
	if f.accountStatus == "BANNED" {
		return GuardVerdict{Hold: true, Reason: "Канал заблоковано: публікація чекає на відновлення"}
	}
	switch proxyState {
	case ProxyBurned:
		return GuardVerdict{Hold: true, Reason: "Проксі " + f.proxy + " спалений: замініть його в паспорті каналу"}
	case ProxyDisabled:
		return GuardVerdict{Hold: true, Reason: "Проксі " + f.proxy + " вимкнений: замініть його в паспорті каналу"}
	}
	return GuardVerdict{Allow: true}
}

func evaluateGuard(ctx context.Context, q studioReader, pubID string) (guardFacts, GuardVerdict, error) {
	f, err := readGuardFacts(ctx, q, pubID)
	if err != nil {
		return f, GuardVerdict{}, err
	}
	state := ProxyActive
	if f.proxy != "" {
		if state, err = proxyStatus(ctx, q, f.proxy); err != nil {
			return f, GuardVerdict{}, err
		}
	}
	return f, f.verdict(state), nil
}

// PublicationGuard checks one publication before any publish or export. A channel never receives a
// video of another brand, language or target list (REJECT: SCHEDULED -> ACTION_REQUIRED with
// NEEDS_HUMAN and a guard_reject event), and a banned channel or a channel behind a burned or
// disabled proxy waits (HOLD: the row stays SCHEDULED, guard_hold is journaled at most hourly).
// With write=false (dry runs) nothing is written and only the verdict is returned.
func (s *Store) PublicationGuard(ctx context.Context, pubID string, now time.Time, write bool) (GuardVerdict, error) {
	f, v, err := evaluateGuard(ctx, s.reader, pubID)
	if err != nil || v.Allow || !write {
		return v, err
	}
	err = s.WithWriteTx(ctx, func(c *sql.Conn) error {
		// Re-read under the write lock: the passport may have changed since the snapshot.
		if f, v, err = evaluateGuard(ctx, c, pubID); err != nil || v.Allow {
			return err
		}
		kind := "guard_hold"
		if !v.Hold {
			kind = "guard_reject"
			if _, err := c.ExecContext(ctx, `UPDATE publications SET status='ACTION_REQUIRED', error_code='NEEDS_HUMAN',
 error_reason=?, worker_boot_id=NULL, locked_at=NULL, next_retry_at=NULL, updated_at=? WHERE id=? AND status='SCHEDULED'`,
				v.Reason, FormatTime(now), pubID); err != nil {
				return err
			}
		}
		return recordChannelEvent(ctx, c, f.account, kind, pubID, v.Reason, now)
	})
	return v, err
}
