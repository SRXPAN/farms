package pipeline

import (
	"context"
	"fmt"
	"strings"

	"farms/internal/db"
	"farms/internal/monetize"
)

// orderPlan is every decision about one video that does not depend on its text: the length, the offer,
// the client and the channels. The old and the new route of a script take it here.
type orderPlan struct {
	videoPlan
	route    db.GeoRoute
	campaign *db.Campaign
}

func (e *Engine) planOrder(ctx context.Context, brand db.Brand, t db.Topic, order StoryOrder) (orderPlan, error) {
	var p orderPlan
	var err error
	if p.videoPlan, err = e.planVideo(ctx, brand, t.ID, monetize.Slug(t.Query)); err != nil {
		return p, err
	}
	if order.Preset != "" {
		p.Preset = order.Preset
	}
	if order.Hold {
		return p, nil
	}
	accounts, err := e.Store.ListAccounts(ctx, brand.ID)
	if err != nil {
		return p, err
	}
	ded, err := activeDedicatedPlan(ctx, e.Store, brand, accounts, e.now())
	if err != nil {
		return p, err
	}
	if ded == nil {
		if p.route, err = e.Store.GeoRouteIn(ctx, brand.ID, t.ID, "", order.Preset, e.now()); err != nil {
			return p, err
		}
		if p.route.Preset != "" {
			p.Preset, p.cta.Platform = p.route.Preset, p.route.Platform
		}
		return p, nil
	}
	p.campaign, p.Preset = &ded.Campaign, ded.Preset
	offer, client := strings.TrimSpace(ded.Campaign.OfferURL), monetize.Slug(ded.Campaign.ClientName)
	if offer != "" {
		if _, err := monetize.OfferURL(offer, ded.Platform, client, "check"); err != nil {
			offer, p.warning = "", fmt.Sprintf("кампанія %s: %v", ded.Campaign.ID, err)
		}
	}
	p.cta = db.VideoCTA{Platform: ded.Platform, Campaign: client, Offer: offer, Applied: true}
	p.text, p.mode = strings.TrimSpace(ded.Campaign.CTAText), "bio_link"
	p.route = db.GeoRoute{Platform: ded.Platform, Preset: ded.Preset, Accounts: []string{ded.Channel}}
	return p, nil
}

func (p orderPlan) campaignID() string {
	if p.campaign == nil {
		return ""
	}
	return p.campaign.ID
}

// storyPool is the footage one video may use, the shots a client asked for first.
func (e *Engine) storyPool(ctx context.Context, topicID string, camp *db.Campaign) (pool []db.TopicShot, pinned, lost bool, err error) {
	if pool, err = e.Store.ListCleanTopicShots(ctx, topicID); err != nil {
		return nil, false, false, err
	}
	pins, err := e.Store.ShotPinMap(ctx, topicID)
	if err != nil {
		return nil, false, false, err
	}
	if camp != nil {
		pool = rankShotsByTags(pool, camp.ShotTags)
	}
	pool, pinned = prepareStoryPool(pool, pins)
	return pool, pinned, !pinned && len(pins) > 0, nil
}

// topicContext is what the writer knows about the topic without research: titles of its footage and the
// article behind it.
func (e *Engine) topicContext(ctx context.Context, t db.Topic, facts grounds, pool []db.TopicShot) string {
	text := freshContext(pool)
	if facts.snapshot != nil {
		return text
	}
	if fact, err := e.Store.GetArticleFactByTopic(ctx, t.ID); err == nil && fact != nil {
		text = strings.TrimSpace(text + "\n\n" + FormatFactsForPrompt(fact, t.Query))
	}
	return text
}
