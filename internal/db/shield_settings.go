package db

import (
	"context"
	"database/sql"
	"errors"
)

// ShieldMinViews is the startup reach floor of a channel: the value saved in its brand's analytics
// studio, or fallback (SHADOWBAN_MIN_VIEWS) while the brand has no studio settings yet.
func (s *Store) ShieldMinViews(ctx context.Context, accountID string, fallback int) (int, error) {
	var v sql.NullInt64
	err := s.reader.QueryRowContext(ctx, `SELECT st.shield_min_views FROM platform_accounts a
 LEFT JOIN studio_brand_settings st ON st.brand_id=a.brand_id WHERE a.id=?`, accountID).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !v.Valid) {
		return fallback, nil
	}
	if err != nil {
		return fallback, err
	}
	return int(v.Int64), nil
}
