// Package biopage renders static, mobile-first bio link pages for brands.
package biopage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/monetize"
)

// BuildResult summarizes a generated static bio page for one brand.
type BuildResult struct {
	BrandID       string
	BrandSlug     string
	Path          string
	OffersCount   int
	ChannelsBuilt int
}

// Build renders and atomically writes data/bio_pages/<slug>/index.html for one brand.
func Build(ctx context.Context, store *db.Store, root, brandID string) (BuildResult, error) {
	if store == nil || strings.TrimSpace(root) == "" {
		return BuildResult{}, errors.New("store and root path are required")
	}
	if !models.IsValidSafeID(brandID) {
		return BuildResult{}, fmt.Errorf("invalid brand_id %q", brandID)
	}
	brand, err := store.GetBrandByID(ctx, brandID)
	if err != nil {
		return BuildResult{}, fmt.Errorf("load brand %s: %w", brandID, err)
	}
	if !models.IsValidSafeID(brand.Slug) {
		return BuildResult{}, fmt.Errorf("invalid brand slug %q", brand.Slug)
	}
	offers, err := store.ListBrandOffers(ctx, brand.ID, true)
	if err != nil {
		return BuildResult{}, fmt.Errorf("list brand offers for %s: %w", brand.ID, err)
	}
	if len(offers) == 0 && strings.TrimSpace(brand.OfferURL) != "" {
		title := strings.TrimSpace(brand.CTAText)
		if title == "" {
			title = "Перейти"
		}
		offers = []db.BrandOffer{{BrandID: brand.ID, Title: title, URL: brand.OfferURL, Active: true}}
	}
	views := buildOfferViews(brand.Slug, offers)
	lang := strings.TrimSpace(brand.Language)
	if lang == "" {
		lang = "en"
	}
	data := pageData{
		Language:  lang,
		BrandName: brand.Name,
		BrandSlug: brand.Slug,
		Niche:     strings.TrimSpace(brand.Niche),
		Initial:   firstRuneUpper(brand.Name, brand.Slug),
		Year:      time.Now().UTC().Year(),
		Offers:    views,
	}
	var buf bytes.Buffer
	if err := pageTmpl.Execute(&buf, data); err != nil {
		return BuildResult{}, fmt.Errorf("render bio page for %s: %w", brand.Slug, err)
	}
	outPath := filepath.Join(root, "data", "bio_pages", brand.Slug, "index.html")
	if err := writeFileAtomic(outPath, buf.Bytes()); err != nil {
		return BuildResult{}, fmt.Errorf("write bio page %s: %w", outPath, err)
	}
	channelsBuilt := 0
	if accounts, err := store.ListAccounts(ctx, brand.ID); err == nil {
		for _, a := range accounts {
			if a.AccountStatus != "ACTIVE" || !models.IsValidSafeID(a.ID) {
				continue
			}
			if _, err := BuildChannel(ctx, store, root, a.ID); err != nil {
				return BuildResult{}, err
			}
			channelsBuilt++
		}
	}
	return BuildResult{
		BrandID:       brand.ID,
		BrandSlug:     brand.Slug,
		Path:          outPath,
		OffersCount:   len(views),
		ChannelsBuilt: channelsBuilt,
	}, nil
}

// BuildAll builds static bio pages for all ACTIVE brands that have active offers or a fallback OfferURL.
func BuildAll(ctx context.Context, store *db.Store, root string) ([]BuildResult, error) {
	if store == nil {
		return nil, errors.New("store is nil")
	}
	brands, err := store.ListBrands(ctx)
	if err != nil {
		return nil, fmt.Errorf("list brands: %w", err)
	}

	results := make([]BuildResult, 0, len(brands))
	for _, b := range brands {
		if b.Status != "ACTIVE" {
			continue
		}
		offers, err := store.ListBrandOffers(ctx, b.ID, true)
		if err != nil {
			return nil, fmt.Errorf("list offers for %s: %w", b.ID, err)
		}
		if len(offers) == 0 && strings.TrimSpace(b.OfferURL) == "" {
			continue
		}
		res, err := Build(ctx, store, root, b.ID)
		if err != nil {
			return nil, err
		}
		results = append(results, res)
	}
	return results, nil
}

func buildOfferViews(brandSlug string, offers []db.BrandOffer) []offerView {
	views := make([]offerView, 0, len(offers))
	for _, o := range offers {
		cleanURL, ok := sanitizeHTTPSURL(o.URL)
		if !ok {
			continue
		}
		contentID := strings.TrimSpace(o.ID)
		if contentID == "" {
			contentID = "brand_default"
		}
		tagged, err := monetize.OfferURL(cleanURL, "biopage", brandSlug, contentID)
		if err != nil {
			continue
		}
		views = append(views, offerView{
			Title:       strings.TrimSpace(o.Title),
			Description: strings.TrimSpace(o.Description),
			URL:         tagged,
			Badge:       strings.TrimSpace(o.Badge),
		})
	}
	return views
}

func sanitizeHTTPSURL(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return "", false
	}
	return trimmed, true
}

func firstRuneUpper(name, fallback string) string {
	s := strings.TrimSpace(name)
	if s == "" {
		s = strings.TrimSpace(fallback)
	}
	if s == "" {
		return "?"
	}
	r, _ := utf8.DecodeRuneInString(s)
	return strings.ToUpper(string(r))
}

func writeFileAtomic(dest string, data []byte) error {
	dir := filepath.Dir(dest)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "index.html.*.part")
	if err != nil {
		return err
	}
	part := f.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(part)
		}
	}()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(part, dest); err != nil {
		return err
	}
	cleanup = false
	return nil
}
