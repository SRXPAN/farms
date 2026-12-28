package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// ErrOfficialTaken protects the brands from each other: the farm knows one Meta account per platform, so a second
// channel on the official service would put its videos on the page of the first one.
var ErrOfficialTaken = errors.New("офіційний сервіс уже публікує для іншого каналу цієї платформи, а підключено лише один акаунт")

// OnlyOfficial fails when another channel of the platform publishes through the official service as well.
func (s *Store) OnlyOfficial(ctx context.Context, platform, id string) error {
	return onlyOfficial(s.reader.QueryRowContext(ctx, officialQuery, platform, id))
}

const officialQuery = `SELECT handle FROM platform_accounts
 WHERE execution_mode='official_api' AND platform=? AND id!=? AND account_status!='BANNED' ORDER BY created_at LIMIT 1`

func onlyOfficial(row *sql.Row) error {
	var handle string
	switch err := row.Scan(&handle); {
	case errors.Is(err, sql.ErrNoRows):
		return nil
	case err != nil:
		return err
	}
	return fmt.Errorf("%w (%s)", ErrOfficialTaken, handle)
}
