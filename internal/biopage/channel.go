package biopage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/monetize"
)

// ChannelOptions configures optional tracker signing when building a channel bio page.
type ChannelOptions struct {
	SignURL func(offerURL, pubID, variantID, platform string) (string, error)
}

// ChannelBuildResult summarizes a generated static bio page for one channel.
type ChannelBuildResult struct {
	AccountID   string `json:"account_id"`
	BrandID     string `json:"brand_id"`
	BrandSlug   string `json:"brand_slug"`
	Platform    string `json:"platform"`
	Handle      string `json:"handle"`
	Path        string `json:"path"`
	OffersCount int    `json:"offers_count"`
	AttrSource  string `json:"attr_source"` // strongest link on the page: tracking_url | variant_id | brand_offer
}

// BuildChannel renders and atomically writes data/bio_pages/<brand_slug>/channels/<account_id>/index.html.
func BuildChannel(ctx context.Context, store *db.Store, root, accountID string) (ChannelBuildResult, error) {
	return BuildChannelWithOptions(ctx, store, root, accountID, ChannelOptions{})
}

// BuildChannelWithOptions renders a channel bio page with optional tracker signing support.
func BuildChannelWithOptions(ctx context.Context, store *db.Store, root, accountID string, opts ChannelOptions) (ChannelBuildResult, error) {
	if store == nil || strings.TrimSpace(root) == "" {
		return ChannelBuildResult{}, errors.New("store and root path are required")
	}
	if !models.IsValidSafeID(accountID) {
		return ChannelBuildResult{}, fmt.Errorf("invalid account_id %q", accountID)
	}
	attr, err := store.LatestChannelAttribution(ctx, accountID)
	if err != nil {
		return ChannelBuildResult{}, fmt.Errorf("load channel attribution for %s: %w", accountID, err)
	}
	brand, err := store.GetBrandByID(ctx, attr.BrandID)
	if err != nil {
		return ChannelBuildResult{}, fmt.Errorf("load brand %s: %w", attr.BrandID, err)
	}
	if !models.IsValidSafeID(brand.Slug) {
		return ChannelBuildResult{}, fmt.Errorf("invalid brand slug %q", brand.Slug)
	}
	offers, err := store.ListBrandOffers(ctx, brand.ID, true)
	if err != nil {
		return ChannelBuildResult{}, fmt.Errorf("list brand offers for %s: %w", brand.ID, err)
	}
	if len(offers) == 0 && strings.TrimSpace(brand.OfferURL) != "" {
		title := strings.TrimSpace(brand.CTAText)
		if title == "" {
			title = "Перейти"
		}
		offers = []db.BrandOffer{{BrandID: brand.ID, Title: title, URL: brand.OfferURL, Active: true}}
	}
	campaign, err := store.ActiveCampaign(ctx, accountID)
	if err != nil {
		return ChannelBuildResult{}, fmt.Errorf("load campaign of %s: %w", accountID, err)
	}
	offers = withClientOffer(offers, campaign, time.Now())
	views, attrSource := buildChannelOfferViews(brand.Slug, attr, offers, opts)
	lang := strings.TrimSpace(brand.Language)
	if lang == "" {
		lang = "en"
	}
	data := pageData{
		Language:  lang,
		BrandName: brand.Name,
		BrandSlug: brand.Slug,
		Niche:     channelSubtitle(attr.Handle, brand.Niche),
		Initial:   firstRuneUpper(brand.Name, brand.Slug),
		Year:      time.Now().UTC().Year(),
		Offers:    views,
	}
	var buf bytes.Buffer
	if err := pageTmpl.Execute(&buf, data); err != nil {
		return ChannelBuildResult{}, fmt.Errorf("render channel bio page for %s: %w", accountID, err)
	}
	outPath := filepath.Join(root, "data", "bio_pages", brand.Slug, "channels", accountID, "index.html")
	if err := writeFileAtomic(outPath, buf.Bytes()); err != nil {
		return ChannelBuildResult{}, fmt.Errorf("write channel bio page %s: %w", outPath, err)
	}
	return ChannelBuildResult{
		AccountID:   attr.AccountID,
		BrandID:     brand.ID,
		BrandSlug:   brand.Slug,
		Platform:    attr.Platform,
		Handle:      attr.Handle,
		Path:        outPath,
		OffersCount: len(views),
		AttrSource:  attrSource,
	}, nil
}

// withClientOffer puts the running client campaign's link first: its videos send viewers to this
// page. An offer the brand already lists is not repeated, and a campaign past its deadline is out.
func withClientOffer(offers []db.BrandOffer, c *db.Campaign, now time.Time) []db.BrandOffer {
	if c == nil || strings.TrimSpace(c.OfferURL) == "" {
		return offers
	}
	if c.EndsAt != nil {
		if end, err := time.Parse(time.RFC3339, *c.EndsAt); err == nil && !end.After(now) {
			return offers
		}
	}
	for _, o := range offers {
		if sameOffer(o.URL, c.OfferURL) {
			return offers
		}
	}
	client := db.BrandOffer{ID: c.ID, Title: c.ClientName, Description: c.CTAText, URL: c.OfferURL, Active: true}
	return append([]db.BrandOffer{client}, offers...)
}

func buildChannelOfferViews(brandSlug string, attr db.ChannelAttribution, offers []db.BrandOffer, opts ChannelOptions) ([]offerView, string) {
	views := make([]offerView, 0, len(offers))
	platform := strings.TrimSpace(attr.Platform)
	if platform == "" {
		platform = "biopage"
	}
	trackingURL, hasTracking := sanitizeHTTPSURL(attr.TrackingURL)
	variantID := strings.TrimSpace(attr.VariantID)
	attrSource := "brand_offer"
	for _, o := range offers {
		cleanURL, ok := sanitizeHTTPSURL(o.URL)
		if !ok {
			continue
		}
		promoted := sameOffer(cleanURL, attr.ResolvedOfferURL)
		var target string
		switch {
		case hasTracking && promoted:
			target = trackingURL
			attrSource = "tracking_url"
		// An organic video promoted nothing: its page still credits the channel's latest video. Only
		// brand offers (BrandID set) are credited so; a client pays for the videos that carry its link.
		case !hasTracking && variantID != "" && (promoted || strings.TrimSpace(attr.ResolvedOfferURL) == "" && o.BrandID != ""):
			if opts.SignURL != nil {
				if signed, err := opts.SignURL(cleanURL, attr.PubID, variantID, platform); err == nil {
					if safeSigned, ok := sanitizeHTTPSURL(signed); ok {
						target = safeSigned
					}
				}
			}
			if target == "" {
				tagged, err := monetize.OfferURL(cleanURL, platform, brandSlug, variantID)
				if err != nil {
					continue
				}
				target = tagged
			}
			attrSource = "variant_id"
		default:
			contentID := strings.TrimSpace(o.ID)
			if contentID == "" {
				contentID = "brand_default"
			}
			tagged, err := monetize.OfferURL(cleanURL, platform, brandSlug, contentID)
			if err != nil {
				continue
			}
			target = tagged
		}
		views = append(views, offerView{
			Title:       strings.TrimSpace(o.Title),
			Description: strings.TrimSpace(o.Description),
			URL:         target,
			Badge:       strings.TrimSpace(o.Badge),
		})
	}
	return views, attrSource
}

// sameOffer reports whether a video's resolved link leads to this offer. Both links get the same
// tags, so only the owner's own part of the address is compared.
func sameOffer(offerURL, resolved string) bool {
	if strings.TrimSpace(resolved) == "" {
		return false
	}
	a, errA := monetize.OfferURL(offerURL, "x", "x", "x")
	b, errB := monetize.OfferURL(resolved, "x", "x", "x")
	return errA == nil && errB == nil && a == b
}

func channelSubtitle(handle, niche string) string {
	h := strings.TrimSpace(handle)
	n := strings.TrimSpace(niche)
	if h != "" && n != "" {
		return h + " · " + n
	}
	if h != "" {
		return h
	}
	return n
}
