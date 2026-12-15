package db

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"farms/internal/monetize"
)

// BrandPolicy is the effective monetization setup and the position in the CTA rotation.
type BrandPolicy struct {
	monetize.Policy
	Slot int `json:"cta_slot"`
}

// VideoCTA is the decision made before the script was written. It is stored with the script in
// one transaction, so a crash can neither lose nor repeat a rotation slot.
type VideoCTA struct {
	Applied bool
	Rotate  bool // takes slot Slot of the 80/20 rotation
	Slot    int
	// Offer is the plain brand link. UTM tags need the variant ID and are added on save.
	Offer, Platform, Campaign string
}

// BrandPolicies returns the settings of all brands by ID.
func (s *Store) BrandPolicies(ctx context.Context) (map[string]BrandPolicy, error) {
	rows, err := s.reader.QueryContext(ctx, "SELECT id,target_duration_preset,cta_rotation_mode,auto_approve_policy,cta_slot FROM brands")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]BrandPolicy{}
	for rows.Next() {
		var id string
		var p BrandPolicy
		if err := rows.Scan(&id, &p.Preset, &p.CTA, &p.Approve, &p.Slot); err != nil {
			return nil, err
		}
		out[id] = p
	}
	return out, rows.Err()
}

// SetBrandPolicy changes the defaults of a brand. The original auto_approve flag follows the policy.
func (s *Store) SetBrandPolicy(ctx context.Context, id string, p monetize.Policy, now time.Time) error {
	if err := p.Validate(false); err != nil {
		return err
	}
	return s.growthUpdate(ctx, `UPDATE brands SET target_duration_preset=?,cta_rotation_mode=?,auto_approve_policy=?,
 auto_approve=?,updated_at=? WHERE id=?`, p.Preset, p.CTA, p.Approve, p.Approve == monetize.ApproveQC, FormatTime(now), id)
}

// SetTopicPolicy overrides the brand for one topic. Empty fields inherit.
func (s *Store) SetTopicPolicy(ctx context.Context, id string, p monetize.Policy) error {
	if err := p.Validate(true); err != nil {
		return err
	}
	return s.growthUpdate(ctx, `UPDATE topics SET target_duration_preset=NULLIF(?,''),cta_rotation_mode=NULLIF(?,''),
 auto_approve_policy=NULLIF(?,'') WHERE id=?`, p.Preset, p.CTA, p.Approve, id)
}

const policyColumns = `coalesce(t.target_duration_preset,b.target_duration_preset),
 coalesce(t.cta_rotation_mode,b.cta_rotation_mode),coalesce(t.auto_approve_policy,b.auto_approve_policy),b.cta_slot`

// PolicyFor resolves topic overrides over the brand defaults. Donor videos have no topic.
func (s *Store) PolicyFor(ctx context.Context, brandID, topicID string) (BrandPolicy, error) {
	var p BrandPolicy
	err := s.reader.QueryRowContext(ctx, `SELECT `+policyColumns+` FROM brands b
 LEFT JOIN topics t ON t.id=? AND t.brand_id=b.id WHERE b.id=?`, topicID, brandID).Scan(&p.Preset, &p.CTA, &p.Approve, &p.Slot)
	return p, err
}

// VariantPreset returns the length the script of a variant was written for.
func (s *Store) VariantPreset(ctx context.Context, id string) (monetize.Preset, error) {
	var preset string
	err := s.reader.QueryRowContext(ctx, "SELECT duration_preset FROM variants WHERE id=?", id).Scan(&preset)
	return monetize.PresetFor(preset), err
}

// saveCTA takes the rotation slot and records the decision inside the caller's transaction.
func saveCTA(ctx context.Context, c *sql.Conn, variantID, brandID string, cta VideoCTA) error {
	if cta.Rotate {
		res, err := c.ExecContext(ctx, "UPDATE brands SET cta_slot=cta_slot+1 WHERE id=? AND cta_slot=?", brandID, cta.Slot)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return errors.New("слот ротації CTA вже зайнято, повторіть генерацію")
		}
	}
	link := ""
	if cta.Applied && cta.Offer != "" {
		var err error
		if link, err = monetize.OfferURL(cta.Offer, cta.Platform, cta.Campaign, variantID); err != nil {
			return err
		}
	}
	_, err := c.ExecContext(ctx, "UPDATE variants SET cta_applied=?,resolved_offer_url=? WHERE id=?", cta.Applied, link, variantID)
	return err
}
