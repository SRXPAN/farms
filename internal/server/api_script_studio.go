package server

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	"farms/internal/db"
	"farms/internal/pipeline"
)

// maxStudioStories caps the drafts sent whole with the studio.
const maxStudioStories = 12

type scriptTopic struct {
	ID       string          `json:"id"`
	Query    string          `json:"query"`
	Accepted int             `json:"accepted"` // shots a script may use
	Sec      int             `json:"sec"`      // 0 keeps the length of the brand
	Angles   []db.TopicAngle `json:"angles"`   // the newest first
	Genre    string          `json:"genre"`
}

// scriptOffer is what the brand sells in its videos and where it is set.
type scriptOffer struct {
	Connected bool   `json:"connected"`
	Title     string `json:"title"`
	Text      string `json:"text"`
	URL       string `json:"url"`
	Host      string `json:"host"`
	// InVideo is false for an offer that lives only on the bio page: videos carry the link of the brand itself.
	InVideo bool `json:"in_video"`
	// Sells is false when every channel of the brand only grows: such videos carry no offer.
	Sells bool `json:"sells"`
}

// scriptSlot is the length of the next automatic video. Drafts keep the length of the brand or the topic.
type scriptSlot struct {
	Platform string `json:"platform"`
	Sec      int    `json:"sec"`
	Reason   string `json:"reason"` // lock: the channel accepts nothing else, geo: chosen by GeoROI
	Note     string `json:"note"`
}

type storyFragment struct {
	StartMs int64  `json:"start_ms"`
	EndMs   int64  `json:"end_ms"`
	Text    string `json:"text"`
}

func (s *Server) scriptMaterials(ctx context.Context, brand db.Brand, out *studioNode) error {
	topics, err := s.opts.Store.ListTopics(ctx)
	if err != nil {
		return err
	}
	mine := []scriptTopic{}
	for _, t := range topics {
		if t.BrandID != brand.ID {
			continue
		}
		angles, err := s.opts.Store.ListTopicAngles(ctx, t.ID)
		if err != nil {
			return err
		}
		row := scriptTopic{ID: t.ID, Query: t.Query, Accepted: t.ShotsClean, Genre: t.Genre, Angles: []db.TopicAngle{}}
		if t.Preset != "" {
			row.Sec = presetSec(t.Preset)
		}
		for i := len(angles) - 1; i >= 0; i-- {
			row.Angles = append(row.Angles, angles[i])
		}
		mine = append(mine, row)
	}
	donors, err := pipeline.ReadyDonors(ctx, s.opts.Store, brand)
	if err != nil {
		return err
	}
	offer, err := s.scriptOffer(ctx, brand)
	if err != nil {
		return err
	}
	slot, err := s.scriptSlot(ctx, brand.ID)
	if err != nil {
		return err
	}
	out.Input["topics"], out.Input["donors"], out.Input["offer"], out.Input["next_slot"] = mine, donors, offer, slot

	state, err := s.scriptState(ctx)
	if err != nil {
		return err
	}
	own := state.Brands[brand.ID]
	stories := []storyView{}
	for _, d := range own.Drafts[:min(len(own.Drafts), maxStudioStories)] {
		v, err := s.opts.Store.GetVariantView(ctx, d.VariantID)
		if err != nil {
			return err
		}
		stories = append(stories, s.parseStory(ctx, v))
	}
	out.Output["active_job"], out.Output["drafts"], out.Output["drafts_count"], out.Output["stories"] = state.Active, own.Drafts, own.DraftsCount, stories
	return nil
}

func (s *Server) scriptOffer(ctx context.Context, brand db.Brand) (scriptOffer, error) {
	o := scriptOffer{Text: strings.TrimSpace(brand.CTAText), URL: strings.TrimSpace(brand.OfferURL)}
	o.InVideo = o.URL != ""
	if brand.ID == "" {
		return o, nil
	}
	list, err := s.opts.Store.ListBrandOffers(ctx, brand.ID, true)
	if err != nil {
		return o, err
	}
	for _, it := range list {
		if o.URL == "" || it.URL == o.URL {
			o.Title, o.URL = it.Title, it.URL
			break
		}
	}
	if u, err := url.Parse(o.URL); err == nil {
		o.Host = strings.TrimPrefix(u.Host, "www.")
	}
	o.Connected = o.URL != ""
	o.Sells, err = s.opts.Store.BrandSells(ctx, brand.ID)
	return o, err
}

func (s *Server) scriptSlot(ctx context.Context, brandID string) (*scriptSlot, error) {
	route, err := s.opts.Store.GeoRouteFor(ctx, brandID, "", "", time.Now())
	if errors.Is(err, db.ErrGeoPaused) || err == nil && (route.Preset == "" || len(route.Accounts) == 0) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	slot := scriptSlot{Platform: route.Platform, Sec: presetSec(route.Preset), Reason: "geo", Note: "Формат каналу вибрав GeoROI"}
	alloc, err := s.opts.Store.GetChannelAllocation(ctx, route.Accounts[0])
	if err != nil {
		return nil, err
	}
	if alloc.LockFormatSec != 0 || alloc.AllocationMode == "manual" {
		slot.Reason, slot.Note = "lock", "Формат каналу закріплено вручну"
	}
	return &slot, nil
}

// storyOrigin tells the author where the script comes from and how long it will sound.
func (s *Server) storyOrigin(ctx context.Context, v db.VariantView, out *storyView) {
	out.SourceType = "topic"
	out.Seconds = pipeline.SpokenSeconds(out.Words, v.DurationPreset)
	src, err := s.opts.Store.GetSource(ctx, v.SourceID)
	if err != nil {
		return
	}
	out.SourceTitle = strings.TrimPrefix(src.Title, "Тема: ")
	if src.OriginPlatform == db.TopicOrigin {
		out.TopicID = src.ExternalID
		return
	}
	out.SourceType, out.SourceID = "donor", src.ID
	clip, err := s.opts.Store.GetClip(ctx, v.ClipID)
	if err != nil {
		return
	}
	text := pipeline.FragmentText(s.opts.Root, clip)
	out.Fragment = &storyFragment{clip.StartMs, clip.EndMs, text}
	out.Words = len(strings.Fields(text))
	out.Seconds = int((clip.EndMs - clip.StartMs + 500) / 1000)
}
