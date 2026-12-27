package pipeline

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"farms/internal/db"
	"farms/internal/direction"
)

const (
	queriesPerRound  = 3
	maxResultsPerTry = 10
)

// ownModifiers drops the list every topic used to get by itself, so only the words of a person stay.
func ownModifiers(t db.Topic) []string {
	if slices.Equal(t.SearchModifiers, []string{"official trailer", "gameplay no commentary", "cinematic 4k"}) {
		return nil
	}
	return t.SearchModifiers
}

func aboutGames(t db.Topic) bool { return direction.IsGame(t.Genre, t.Query, t.AngleBrief) }

// scoutQuery picks the search words and depth of a round. The first one uses the topic's own
// modifiers, later ones rotate through the wider list and look deeper into the results.
func scoutQuery(t db.Topic) (modifiers []string, perQuery int) {
	own := ownModifiers(t)
	if len(own) == 0 {
		own = direction.Modifiers(aboutGames(t), 0)
	}
	if t.ScoutRound <= 0 {
		return own, 2
	}
	var all []string
	for _, m := range append(direction.Modifiers(aboutGames(t), t.ScoutRound), own...) {
		if !slices.ContainsFunc(all, func(have string) bool { return strings.EqualFold(have, m) }) {
			all = append(all, m)
		}
	}
	for i := range queriesPerRound {
		modifiers = append(modifiers, all[((t.ScoutRound-1)*queriesPerRound+i)%len(all)])
	}
	return modifiers, min(3+t.ScoutRound, maxResultsPerTry)
}

// maxTargetVideos bounds the downloads of one search for particular scenes.
const maxTargetVideos = 6

// scoutPlan is what one search looks for. Without targets it is the general search of a topic.
type scoutPlan struct {
	targets  []string // short searches, one per picture
	pictures []string // the wanted pictures, for the check of the found ones
}

// scoutScenes looks for the pictures of particular scenes. Nothing to look for is an empty answer.
func (e *Engine) scoutScenes(ctx context.Context, sb *topicStoryboard, scenes []int, round int) (ScoutResult, error) {
	t, err := e.Store.GetTopic(ctx, sb.TopicID)
	if err != nil {
		return ScoutResult{}, err
	}
	t.Genre = sb.Genre // the order decides, whatever the topic is usually about
	var plan scoutPlan
	var wanted []direction.Wanted
	for _, i := range scenes {
		wanted = append(wanted, direction.Wanted{Need: sb.needOf(i), Visual: sb.Scenes[i].Visual})
		plan.pictures = append(plan.pictures, sb.Scenes[i].Visual)
	}
	if plan.targets = direction.Queries(t.Query, wanted, round); len(plan.targets) == 0 {
		return ScoutResult{Warnings: []string{"для цих сцен немає що шукати в бібліотеках"}}, nil
	}
	if e.script != nil {
		e.script.set(ScriptFootage)
	}
	return e.scout(ctx, t, plan)
}

// sources joins the setting of the brand with the subject. Libraries go first. The open web has footage
// with unknown rights, so it is asked only about games or with the words of a person.
func (p scoutPlan) sources(t db.Topic, st db.StudioBrand) map[string]any {
	if len(p.targets) == 0 {
		return nil
	}
	list := []string{}
	if st.StockSearch {
		list = []string{"commons", "pexels", "pixabay"}
	}
	return map[string]any{"targets": p.targets, "sources": list, "max_videos": maxTargetVideos,
		"web_search": aboutGames(t) || len(ownModifiers(t)) > 0}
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
// with other words. A topic that already has footage, or was asked about one scene, stays usable.
func (e *Engine) finishEmptySearch(ctx context.Context, topicID, reason string, tried []string, calm bool) (ScoutResult, error) {
	res := ScoutResult{Warnings: []string{"нових планів не знайдено: " + reason}}
	if err := e.Store.RememberFootage(ctx, topicID, tried, e.now()); err != nil {
		return res, err
	}
	if calm {
		return res, e.Store.SetTopicStatus(ctx, topicID, db.TopicReady, "", e.now())
	}
	_ = e.Store.SetTopicStatus(ctx, topicID, db.TopicFailed, reason, e.now())
	return res, fmt.Errorf("footage scout: %s", reason)
}
