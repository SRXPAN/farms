package pipeline

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"farms/internal/db"
)

// DefaultTopicModifiers steer ytsearch towards clean footage (no facecam, no commentary).
var DefaultTopicModifiers = []string{"official trailer", "gameplay no commentary", "cinematic 4k"}

// refillModifiers widen the search once the first results of a topic are used up.
var refillModifiers = []string{
	"gameplay no commentary", "cinematic trailer", "showcase", "walkthrough no commentary",
	"4k footage", "teaser", "graphics comparison", "b-roll", "open world tour",
}

const (
	queriesPerRound  = 3
	maxResultsPerTry = 10
)

// scoutQuery picks the search words and depth of a round. The first one uses the topic's own
// modifiers, later ones rotate through the wider list and look deeper into the results.
func scoutQuery(own []string, round int) (modifiers []string, perQuery int) {
	if len(own) == 0 {
		own = DefaultTopicModifiers
	}
	if round <= 0 {
		return own, 2
	}
	var all []string
	for _, m := range append(slices.Clone(refillModifiers), own...) {
		if !slices.ContainsFunc(all, func(have string) bool { return strings.EqualFold(have, m) }) {
			all = append(all, m)
		}
	}
	for i := range queriesPerRound {
		modifiers = append(modifiers, all[((round-1)*queriesPerRound+i)%len(all)])
	}
	return modifiers, min(3+round, maxResultsPerTry)
}

// knownVideos lists the URLs a search must skip: everything ever downloaded for the topic.
func (e *Engine) knownVideos(ctx context.Context, topicID string, shots []db.TopicShot) ([]string, error) {
	urls, err := e.Store.KnownFootage(ctx, topicID)
	if err != nil {
		return nil, err
	}
	for _, sh := range shots {
		urls = append(urls, sh.SourceURL)
	}
	slices.Sort(urls)
	return slices.DeleteFunc(slices.Compact(urls), func(u string) bool { return u == "" }), nil
}

// videoURLs reads the downloaded videos from the adapter reply.
func videoURLs(videos []map[string]any) []string {
	var out []string
	for _, v := range videos {
		if url := strVal(v, "url"); url != "" {
			out = append(out, url)
		}
	}
	return out
}

// finishEmptySearch handles a search that worked but gave no new shots. The next attempt continues
// with other words. A topic that already has footage stays usable.
func (e *Engine) finishEmptySearch(ctx context.Context, topicID, reason string, tried []string, hasShots bool) (ScoutResult, error) {
	res := ScoutResult{Warnings: []string{"нових планів не знайдено: " + reason}}
	if err := e.Store.RememberFootage(ctx, topicID, tried, e.now()); err != nil {
		return res, err
	}
	if hasShots {
		return res, e.Store.SetTopicStatus(ctx, topicID, db.TopicReady, "", e.now())
	}
	_ = e.Store.SetTopicStatus(ctx, topicID, db.TopicFailed, reason, e.now())
	return res, fmt.Errorf("footage scout: %s", reason)
}
