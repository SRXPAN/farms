package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"farms/internal/models"
)

// BrandOffer represents one curated BioPage offer link attached to a brand.
type BrandOffer struct {
	ID          string `json:"id"`
	BrandID     string `json:"brand_id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	URL         string `json:"url"`
	Badge       string `json:"badge"`
	SortOrder   int    `json:"sort_order"`
	Active      bool   `json:"active"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

func validateOfferURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return "", errors.New("URL офера має починатися з https://, містити хост і бути без облікових даних")
	}
	return raw, nil
}

// AddBrandOffer validates and inserts a new BioPage offer for a brand.
func (s *Store) AddBrandOffer(ctx context.Context, o BrandOffer, now time.Time) (BrandOffer, error) {
	o.BrandID = strings.TrimSpace(o.BrandID)
	o.Title = strings.TrimSpace(o.Title)
	o.Description = strings.TrimSpace(o.Description)
	o.Badge = strings.TrimSpace(o.Badge)
	if !models.IsValidSafeID(o.BrandID) {
		return BrandOffer{}, errors.New("некоректний brand_id")
	}
	if o.Title == "" || utf8.RuneCountInString(o.Title) > 80 {
		return BrandOffer{}, errors.New("назва офера має бути непорожньою (до 80 символів)")
	}
	cleanURL, err := validateOfferURL(o.URL)
	if err != nil {
		return BrandOffer{}, err
	}
	o.URL = cleanURL

	o.ID = strings.TrimSpace(o.ID)
	if o.ID == "" {
		o.ID = "off_" + shortHashHex(fmt.Sprintf("%s:%s:%s:%d", o.BrandID, o.Title, o.URL, now.UnixNano()), 10)
	} else if !models.IsValidSafeID(o.ID) {
		return BrandOffer{}, errors.New("некоректний offer id")
	}

	ts := FormatTime(now)
	var out BrandOffer
	err = s.WithWriteTx(ctx, func(c *sql.Conn) error {
		return c.QueryRowContext(ctx, `
INSERT INTO brand_offers(id, brand_id, title, description, url, badge, sort_order, active, created_at, updated_at)
VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING id, brand_id, title, description, url, badge, sort_order, active, created_at, updated_at`,
			o.ID, o.BrandID, o.Title, o.Description, o.URL, o.Badge, o.SortOrder, o.Active, ts, ts).
			Scan(&out.ID, &out.BrandID, &out.Title, &out.Description, &out.URL, &out.Badge, &out.SortOrder, &out.Active, &out.CreatedAt, &out.UpdatedAt)
	})
	return out, err
}

// ListBrandOffers returns offers for brandID (or all brands when brandID is empty), ordered by sort_order.
func (s *Store) ListBrandOffers(ctx context.Context, brandID string, activeOnly bool) ([]BrandOffer, error) {
	brandID = strings.TrimSpace(brandID)
	if brandID != "" && !models.IsValidSafeID(brandID) {
		return nil, errors.New("некоректний brand_id")
	}
	rows, err := s.reader.QueryContext(ctx, `
SELECT id, brand_id, title, description, url, badge, sort_order, active, created_at, updated_at
FROM brand_offers
WHERE (?1 = '' OR brand_id = ?1) AND (?2 = 0 OR active = 1)
ORDER BY sort_order ASC, created_at ASC, id ASC`, brandID, activeOnly)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BrandOffer{}
	for rows.Next() {
		var o BrandOffer
		if err := rows.Scan(&o.ID, &o.BrandID, &o.Title, &o.Description, &o.URL, &o.Badge, &o.SortOrder, &o.Active, &o.CreatedAt, &o.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// UpdateBrandOfferActive enables or disables a BioPage offer.
func (s *Store) UpdateBrandOfferActive(ctx context.Context, id string, active bool, now time.Time) error {
	if !models.IsValidSafeID(id) {
		return errors.New("некоректний offer id")
	}
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		res, err := c.ExecContext(ctx, `UPDATE brand_offers SET active = ?, updated_at = ? WHERE id = ?`, active, FormatTime(now), id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return sql.ErrNoRows
		}
		return nil
	})
}

// DeleteBrandOffer deletes a BioPage offer by ID.
func (s *Store) DeleteBrandOffer(ctx context.Context, id string) error {
	if !models.IsValidSafeID(id) {
		return errors.New("некоректний offer id")
	}
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		res, err := c.ExecContext(ctx, `DELETE FROM brand_offers WHERE id = ?`, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return sql.ErrNoRows
		}
		return nil
	})
}
