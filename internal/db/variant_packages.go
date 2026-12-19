package db

import (
	"context"
	"encoding/json"
)

// ListVariantPackages returns what outbox.PackageDir needs for every publication of the given
// variants, exported ones first. One query serves a whole gallery page.
func (s *Store) ListVariantPackages(ctx context.Context, variantIDs []string) ([]PublicationDetail, error) {
	if len(variantIDs) == 0 {
		return nil, nil
	}
	ids, err := json.Marshal(variantIDs)
	if err != nil {
		return nil, err
	}
	rows, err := s.reader.QueryContext(ctx, `
SELECT p.id, p.variant_id, p.account_id, p.scheduled_at, p.status, b.target_timezone
FROM publications p JOIN variants v ON v.id = p.variant_id JOIN brands b ON b.id = v.brand_id
WHERE p.variant_id IN (SELECT value FROM json_each(?))
ORDER BY p.status = 'EXPORTED' DESC, p.scheduled_at DESC, p.id`, string(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PublicationDetail
	for rows.Next() {
		var p PublicationDetail
		if err := rows.Scan(&p.ID, &p.VariantID, &p.AccountID, &p.ScheduledAt, &p.Status, &p.TargetTimezone); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
