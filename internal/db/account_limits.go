package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"farms/internal/models"
)

// AccountLimits are the editorial limits of one channel. They apply to new schedule slots only.
type AccountLimits struct {
	MaxPostsPerDay int    `json:"max_posts_per_day"`
	WindowStart    string `json:"posting_window_start"`
	WindowEnd      string `json:"posting_window_end"`
	CTAMode        string `json:"cta_mode"`
}

// SetAccountLimits replaces the daily limit, the posting window and the CTA placement of an account.
func (s *Store) SetAccountLimits(ctx context.Context, id string, l AccountLimits, now time.Time) error {
	if !models.IsValidSafeID(id) {
		return errors.New("некоректний ідентифікатор каналу")
	}
	return s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		return writeAccountLimits(ctx, conn, id, l, now)
	})
}

func writeAccountLimits(ctx context.Context, conn *sql.Conn, id string, l AccountLimits, now time.Time) error {
	l.WindowStart, l.WindowEnd = strings.TrimSpace(l.WindowStart), strings.TrimSpace(l.WindowEnd)
	switch {
	case l.MaxPostsPerDay < 1 || l.MaxPostsPerDay > 20:
		return errors.New("ліміт публікацій має бути від 1 до 20 на добу")
	case !isValidHHMM(l.WindowStart) || !isValidHHMM(l.WindowEnd):
		return errors.New("вікно публікації має бути у форматі HH:MM")
	case !slices.Contains(validCTAModes, l.CTAMode):
		return fmt.Errorf("некоректний режим заклику %q", l.CTAMode)
	}
	if l.WindowStart >= l.WindowEnd {
		return errors.New("завершення вікна має бути після початку")
	}
	res, err := conn.ExecContext(ctx, `UPDATE platform_accounts SET
 max_posts_per_day=?, posting_window_start=?, posting_window_end=?, cta_mode=?, updated_at=? WHERE id=?`,
		l.MaxPostsPerDay, l.WindowStart, l.WindowEnd, l.CTAMode, FormatTime(now), id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return errors.New("канал не знайдено")
	}
	return nil
}
