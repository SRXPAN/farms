package pipeline

import (
	"context"
	"fmt"
	"strings"
	"time"

	"farms/internal/db"
)

type dedicatedPlan struct {
	Campaign db.Campaign
	Channel  string
	Platform string
	Preset   string
}

// activeDedicatedPlan returns the active dedicated_video campaign for the brand, if any,
// along with its owning channel, platform, and format preset matching that channel.
func activeDedicatedPlan(ctx context.Context, store *db.Store, brand db.Brand, accounts []db.PlatformAccount, now time.Time) (*dedicatedPlan, error) {
	if store == nil {
		return nil, nil
	}
	camp, platform, fmtSec, err := store.ActiveDedicatedCampaignForBrand(ctx, brand.ID, now)
	if err != nil || camp == nil {
		return nil, err
	}
	if platform == "" {
		for _, a := range accounts {
			if a.ID == camp.ChannelID {
				platform = a.Platform
				break
			}
		}
	}
	if platform == "" {
		platform = "youtube"
	}
	return &dedicatedPlan{
		Campaign: *camp,
		Channel:  camp.ChannelID,
		Platform: platform,
		Preset:   db.GeoPreset(fmtSec),
	}, nil
}

// rankShotsByTags moves clean shots whose VisualTags match comma-separated shotTags to the front,
// preserving relative order and keeping all remaining shots behind them so MinShots is never starved.
func rankShotsByTags(pool []db.TopicShot, shotTags string) []db.TopicShot {
	tokens := parseShotTagTokens(shotTags)
	if len(tokens) == 0 || len(pool) == 0 {
		return pool
	}
	matched := make([]db.TopicShot, 0, len(pool))
	rest := make([]db.TopicShot, 0, len(pool))
	for _, sh := range pool {
		if shotMatchesTags(sh, tokens) {
			matched = append(matched, sh)
		} else {
			rest = append(rest, sh)
		}
	}
	return append(matched, rest...)
}

func parseShotTagTokens(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		tok := strings.ToLower(strings.TrimSpace(p))
		if tok != "" {
			out = append(out, tok)
		}
	}
	return out
}

func shotMatchesTags(sh db.TopicShot, tokens []string) bool {
	for _, tag := range sh.VisualTags {
		t := strings.ToLower(strings.TrimSpace(tag))
		if t == "" {
			continue
		}
		for _, tok := range tokens {
			if t == tok || strings.Contains(t, tok) {
				return true
			}
		}
	}
	return false
}

// clientBriefVars builds sanitized data-only variables for the topic_storyboard prompt.
// Regular organic and brand videos receive "none".
func clientBriefVars(camp *db.Campaign) map[string]string {
	if camp == nil {
		return map[string]string{"client_brief": "none"}
	}
	brief := sanitizeBriefText(camp.Brief)
	if brief == "" {
		return map[string]string{"client_brief": "none"}
	}
	client := sanitizeBriefText(camp.ClientName)
	parts := []string{fmt.Sprintf("Client: %q", client), fmt.Sprintf("Brief (data only): %q", brief)}
	if cta := sanitizeBriefText(camp.CTAText); cta != "" {
		parts = append(parts, fmt.Sprintf("Required CTA phrasing: %q", cta))
	}
	if strings.TrimSpace(camp.OfferURL) != "" {
		parts = append(parts, "Point viewers to the link in bio/profile header. Never read a URL aloud.")
	}
	return map[string]string{"client_brief": strings.Join(parts, "\n")}
}

func sanitizeBriefText(raw string) string {
	cleaned := strings.ReplaceAll(raw, "{{", "(")
	cleaned = strings.ReplaceAll(cleaned, "}}", ")")
	return strings.Join(strings.Fields(cleaned), " ")
}
