package server

import (
	"context"
	"net/url"
	"slices"
	"strings"

	"farms/internal/db"
)

// maxWall bounds the wall of the studio. Topics stay far below it, so the counters of the wall and
// of the schema describe the same shots.
const maxWall = 1000

type studioShot struct {
	TextHint   *db.ShotTextHint `json:"text_hint,omitempty"`
	OCRStatus  string           `json:"ocr_status"`
	ID         string           `json:"id"`
	TopicID    string           `json:"topic_id"`
	DurationMs int64            `json:"duration_ms"`
	IsClean    *bool            `json:"is_clean"`
	Status     string           `json:"status"`
	Manual     bool             `json:"manual"`
	PinHook    bool             `json:"pin_hook"`
	VisualTags []string         `json:"visual_tags,omitempty"`
	UsageCount int              `json:"usage_count"`
	Source     string           `json:"source"`       // platform of the donor
	SourceID   string           `json:"source_id"`    // one donor video or one uploaded file
	SourceName string           `json:"source_title"` // may be empty
	Thumb      string           `json:"thumb"`
	Distance   int              `json:"hash_distance"` // to the closest earlier shot, -1 without hashes
	Twin       string           `json:"twin_id,omitempty"`
	CreatedAt  string           `json:"created_at"`
}

// studioShots lists the newest shots of a topic with their distance to everything seen before.
func (s *Server) studioShots(ctx context.Context, topicID string) ([]studioShot, error) {
	list, err := s.opts.Store.ListTopicShots(ctx, topicID)
	if err != nil {
		return nil, err
	}
	index, err := s.opts.Store.ShotHashIndex(ctx)
	if err != nil {
		return nil, err
	}
	pins, err := s.opts.Store.ShotPinMap(ctx, topicID)
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(list, func(a, b db.TopicShot) int { return -cmpString(a.CreatedAt, b.CreatedAt) })
	if len(list) > maxWall {
		list = list[:maxWall]
	}
	out := make([]studioShot, len(list))
	for i, sh := range list {
		ocrStatus := "unscanned"
		if sh.TextHint != nil {
			if sh.TextHint.Hits > 0 {
				ocrStatus = "text_detected"
			} else {
				ocrStatus = "clean"
			}
		}
		row := studioShot{TextHint: sh.TextHint, OCRStatus: ocrStatus, ID: sh.ID, TopicID: sh.TopicID, DurationMs: sh.DurationMs, IsClean: sh.IsClean, Manual: sh.Manual,
			PinHook: pins[sh.ID], VisualTags: sh.VisualTags,
			UsageCount: sh.UsageCount, Source: shotSource(sh.SourceURL), SourceID: sh.SourceID(), SourceName: sh.SourceTitle, Distance: -1, CreatedAt: sh.CreatedAt}
		if s.available(sh.ThumbPath) {
			row.Thumb = "/media/shot/" + sh.ID + "/thumb"
		}
		for _, other := range index {
			if other.ID == sh.ID {
				break // the index is ordered: only earlier shots count
			}
			for _, pair := range [][2]string{{sh.DHash, other.DHash}, {sh.PHash, other.PHash}} {
				if d, ok := db.HammingDistanceHex(pair[0], pair[1]); ok && (row.Distance < 0 || d < row.Distance) {
					row.Distance, row.Twin = d, other.ID
				}
			}
		}
		out[i] = row
	}
	return out, nil
}

func shotSource(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "local"
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	for _, known := range [][2]string{{"pexels", "pexels"}, {"pixabay", "pixabay"}, {"wikimedia.org", "commons"}, {"youtu", "youtube"}, {"tiktok", "tiktok"}} {
		if strings.Contains(host, known[0]) {
			return known[1]
		}
	}
	return host
}
