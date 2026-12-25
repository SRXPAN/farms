package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"farms/internal/models"
)

// ChannelAttribution holds a channel's identity and its most relevant publication
// for attributing link-in-bio clicks.
type ChannelAttribution struct {
	AccountID        string `json:"account_id"`
	BrandID          string `json:"brand_id"`
	Platform         string `json:"platform"`
	Handle           string `json:"handle"`
	PubID            string `json:"pub_id,omitempty"`
	VariantID        string `json:"variant_id,omitempty"`
	TrackingURL      string `json:"tracking_url,omitempty"`
	ResolvedOfferURL string `json:"resolved_offer_url,omitempty"`
}

const latestChannelAttrSQL = `SELECT p.id, p.variant_id, coalesce(p.tracking_url, ''), coalesce(v.resolved_offer_url, '')
FROM publications p
LEFT JOIN variants v ON v.id = p.variant_id
WHERE p.account_id = ? AND p.status IN ('PUBLISHED', 'DRAFT_UPLOADED', 'EXPORTED')
ORDER BY
  CASE p.status
    WHEN 'PUBLISHED' THEN 0
    WHEN 'DRAFT_UPLOADED' THEN 1
    WHEN 'EXPORTED' THEN 2
  END ASC,
  coalesce(p.published_at, p.updated_at, p.created_at) DESC,
  p.created_at DESC
LIMIT 1`

// LatestChannelAttribution returns the account metadata and its latest publication
// preferring PUBLISHED, then DRAFT_UPLOADED, then EXPORTED.
func (s *Store) LatestChannelAttribution(ctx context.Context, accountID string) (ChannelAttribution, error) {
	if !models.IsValidSafeID(accountID) {
		return ChannelAttribution{}, fmt.Errorf("invalid account_id %q", accountID)
	}
	var attr ChannelAttribution
	err := s.reader.QueryRowContext(ctx,
		`SELECT id, brand_id, platform, handle FROM platform_accounts WHERE id = ?`, accountID,
	).Scan(&attr.AccountID, &attr.BrandID, &attr.Platform, &attr.Handle)
	if err != nil {
		return ChannelAttribution{}, err
	}
	err = s.reader.QueryRowContext(ctx, latestChannelAttrSQL, accountID).
		Scan(&attr.PubID, &attr.VariantID, &attr.TrackingURL, &attr.ResolvedOfferURL)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return ChannelAttribution{}, err
	}
	return attr, nil
}
