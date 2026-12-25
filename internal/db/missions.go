package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"farms/internal/models"
)

// Channel missions (0025). The base mission is the owner's standing choice; the effective mission
// differs from it only while an overlay is active: a client campaign (client_order, P1) or the warmup
// that ban recovery starts (warmup, P4). Automation never writes the passport fields.
const (
	MissionClientOrder = "client_order"
	MissionOwnProduct  = "own_product"
	MissionGrowth      = "growth"
	MissionWarmup      = "warmup"
)

var missionPriority = map[string]int{
	MissionClientOrder: 1,
	MissionOwnProduct:  2,
	MissionGrowth:      3,
	MissionWarmup:      4,
}

// ValidMission reports whether m is one of the four missions.
func ValidMission(m string) bool { _, ok := missionPriority[m]; return ok }

// DefaultPriority is the queue priority a mission gets unless the owner overrides it (1 = first).
func DefaultPriority(m string) int {
	if p, ok := missionPriority[m]; ok {
		return p
	}
	return 3
}

// ChannelMission is the mission state of one channel.
type ChannelMission struct {
	Mission      string `json:"mission"`
	BaseMission  string `json:"base_mission"`
	Priority     int    `json:"priority"`
	BasePriority int    `json:"base_priority"`
	// Overlay names what holds the effective mission away from the base: "", "campaign" or "warmup".
	Overlay string `json:"overlay"`
}

// MissionInput is the owner's change. Zero BasePriority means the default of BaseMission.
// Priority overrides the effective priority while a campaign is active and is ignored otherwise.
type MissionInput struct {
	BaseMission  string `json:"base_mission"`
	BasePriority int    `json:"base_priority"`
	Priority     int    `json:"priority"`
}

const activeCampaignSQL = `EXISTS (SELECT 1 FROM channel_campaigns c WHERE c.channel_id=platform_accounts.id AND c.active=1)`

func readMission(ctx context.Context, q studioReader, id string) (ChannelMission, error) {
	var m ChannelMission
	var campaign bool
	err := q.QueryRowContext(ctx, `SELECT mission, base_mission, priority, base_priority, `+activeCampaignSQL+`
 FROM platform_accounts WHERE id=?`, id).Scan(&m.Mission, &m.BaseMission, &m.Priority, &m.BasePriority, &campaign)
	if errors.Is(err, sql.ErrNoRows) {
		return m, fmt.Errorf("канал %q не знайдено", id)
	}
	// Warmup after a recovery outranks a running campaign: the campaign waits (no CTA is stamped
	// while warming up) and takes over again when the account graduates.
	switch {
	case m.Mission == MissionWarmup && m.BaseMission != MissionWarmup:
		m.Overlay = "warmup"
	case campaign:
		m.Overlay = "campaign"
	}
	return m, err
}

// ChannelMission returns the mission state of a channel.
func (s *Store) ChannelMission(ctx context.Context, id string) (ChannelMission, error) {
	return readMission(ctx, s.reader, id)
}

// SetChannelMission stores the owner's base mission and priority. An explicit choice ends the
// warmup overlay; an active campaign keeps the channel on client_order until it ends.
func (s *Store) SetChannelMission(ctx context.Context, id string, in MissionInput, now time.Time) (ChannelMission, error) {
	in.BaseMission = strings.TrimSpace(in.BaseMission)
	if !models.IsValidSafeID(id) {
		return ChannelMission{}, errors.New("некоректний ID каналу")
	}
	if !ValidMission(in.BaseMission) {
		return ChannelMission{}, errors.New("місія має бути client_order, own_product, growth або warmup")
	}
	if in.BasePriority == 0 {
		in.BasePriority = DefaultPriority(in.BaseMission)
	}
	if in.BasePriority < 1 || in.BasePriority > 4 || in.Priority < 0 || in.Priority > 4 {
		return ChannelMission{}, errors.New("пріоритет має бути від P1 до P4")
	}
	var out ChannelMission
	err := s.WithWriteTx(ctx, func(c *sql.Conn) error {
		if _, err := readMission(ctx, c, id); err != nil {
			return err
		}
		ts := FormatTime(now)
		if _, err := c.ExecContext(ctx, `UPDATE platform_accounts SET base_mission=?, base_priority=?, updated_at=? WHERE id=?`,
			in.BaseMission, in.BasePriority, ts, id); err != nil {
			return err
		}
		if err := recomputeMission(ctx, c, id, now); err != nil {
			return err
		}
		if in.Priority > 0 {
			if _, err := c.ExecContext(ctx, `UPDATE platform_accounts SET priority=? WHERE id=? AND `+activeCampaignSQL,
				in.Priority, id); err != nil {
				return err
			}
		}
		var err error
		if out, err = readMission(ctx, c, id); err != nil {
			return err
		}
		return recordChannelEvent(ctx, c, id, "mission", "",
			fmt.Sprintf("Місія: %s · P%d", MissionLabel(out.BaseMission), out.BasePriority), now)
	})
	return out, err
}

// recomputeMission derives the effective mission from the base and an active campaign.
// It is the single exit from every overlay: campaign end, warmup graduation, owner choice.
func recomputeMission(ctx context.Context, c *sql.Conn, id string, now time.Time) error {
	_, err := c.ExecContext(ctx, `UPDATE platform_accounts SET
 mission=CASE WHEN `+activeCampaignSQL+` THEN 'client_order' ELSE base_mission END,
 priority=CASE WHEN `+activeCampaignSQL+` THEN 1 ELSE base_priority END,
 updated_at=? WHERE id=?`, FormatTime(now), id)
	return err
}

// EndWarmupOverlay returns a channel that ban recovery put into warmup to its base mission (or to
// its campaign). Call it inside the transaction that graduates the account from WARMING_UP.
func EndWarmupOverlay(ctx context.Context, c *sql.Conn, id string, now time.Time) error {
	var mission, base string
	err := c.QueryRowContext(ctx, `SELECT mission, base_mission FROM platform_accounts WHERE id=?`, id).Scan(&mission, &base)
	if errors.Is(err, sql.ErrNoRows) || mission != MissionWarmup || base == MissionWarmup {
		return nil
	}
	if err != nil {
		return err
	}
	if err := recomputeMission(ctx, c, id, now); err != nil {
		return err
	}
	return recordChannelEvent(ctx, c, id, "mission", "", "Прогрів завершено: місія "+MissionLabel(base), now)
}

// BrandSells reports whether a video of the brand may carry its CTA: some live channel sells
// (own_product or client_order, not warming up), or the brand has no live channel yet. Otherwise a
// CTA video would have no destination, because growth and warmup channels never receive one.
func (s *Store) BrandSells(ctx context.Context, brandID string) (bool, error) {
	var live, selling bool
	err := s.reader.QueryRowContext(ctx, `SELECT
 EXISTS(SELECT 1 FROM platform_accounts WHERE brand_id=?1 AND account_status!='BANNED'),
 EXISTS(SELECT 1 FROM platform_accounts WHERE brand_id=?1 AND account_status!='BANNED'
  AND base_mission IN ('own_product','client_order') AND mission!='warmup')`, brandID).Scan(&live, &selling)
	return selling || !live, err
}

// MissionLabel is the operator-facing name of a mission.
func MissionLabel(m string) string {
	switch m {
	case MissionClientOrder:
		return "Замовлення клієнта"
	case MissionOwnProduct:
		return "Свій продукт"
	case MissionWarmup:
		return "Прогрів"
	default:
		return "Ріст / Охоплення"
	}
}

// ChannelEvent is one line of a channel's journal.
type ChannelEvent struct {
	ID        int64  `json:"id"`
	ChannelID string `json:"channel_id"`
	Kind      string `json:"kind"`
	RefID     string `json:"ref_id"`
	Message   string `json:"message"`
	CreatedAt string `json:"created_at"`
}

const eventRetention = 30 * 24 * time.Hour

// recordChannelEvent appends to the journal. Guard events repeat every publisher pass, so the same
// refusal of the same job is written at most once an hour.
func recordChannelEvent(ctx context.Context, c *sql.Conn, id, kind, ref, msg string, now time.Time) error {
	ts := FormatTime(now)
	if strings.HasPrefix(kind, "guard_") {
		var seen bool
		if err := c.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM channel_events
 WHERE channel_id=? AND kind=? AND ref_id=? AND message=? AND created_at>?)`,
			id, kind, ref, msg, FormatTime(now.Add(-time.Hour))).Scan(&seen); err != nil || seen {
			return err
		}
	}
	if _, err := c.ExecContext(ctx, `INSERT INTO channel_events(channel_id, kind, ref_id, message, created_at) VALUES(?,?,?,?,?)`,
		id, kind, ref, msg, ts); err != nil {
		return err
	}
	_, err := c.ExecContext(ctx, `DELETE FROM channel_events WHERE created_at<?`, FormatTime(now.Add(-eventRetention)))
	return err
}

// RecordChannelEvent writes one journal line in its own transaction (guards outside a transaction).
func (s *Store) RecordChannelEvent(ctx context.Context, id, kind, ref, msg string, now time.Time) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error { return recordChannelEvent(ctx, c, id, kind, ref, msg, now) })
}

// ListChannelEvents returns the newest journal lines of one channel, or of all channels for "".
func (s *Store) ListChannelEvents(ctx context.Context, id string, limit int) ([]ChannelEvent, error) {
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	rows, err := s.reader.QueryContext(ctx, `SELECT id, channel_id, kind, ref_id, message, created_at FROM channel_events
 WHERE (?1='' OR channel_id=?1) ORDER BY id DESC LIMIT ?2`, strings.TrimSpace(id), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ChannelEvent{}
	for rows.Next() {
		var e ChannelEvent
		if err := rows.Scan(&e.ID, &e.ChannelID, &e.Kind, &e.RefID, &e.Message, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
