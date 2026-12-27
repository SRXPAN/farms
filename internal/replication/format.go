package replication

import (
	"context"
	"fmt"
	"os"
	"strings"

	"farms/internal/monetize"
)

// fitScenes prepares the cut list before translation. The translator keeps the
// resulting shot indices fixed, and the renderer gets one local shot ID per scene.
func (s *Service) fitScenes(ctx context.Context, topic string, src storyboard, preset monetize.Preset) (storyboard, error) {
	pool, err := s.Store.ListCleanTopicShots(ctx, topic)
	if err != nil {
		return storyboard{}, err
	}
	available := make(map[string]bool, len(pool))
	for _, shot := range pool {
		available[shot.ID] = true
	}
	for _, id := range src.ShotIDs {
		if id == "" { // a drawn scene
			continue
		}
		if _, ok := available[id]; !ok {
			return storyboard{}, fmt.Errorf("шот %s недоступний у цільовій темі", id)
		}
		available[id] = false
	}
	n := len(src.Scenes)
	if n >= preset.MinScenes && n <= preset.MaxScenes {
		return src, nil
	}
	count := preset.MinScenes
	if n > preset.MaxScenes {
		count = min(preset.MaxScenes, max(count, n/2))
	}
	out := src
	out.Scenes = make([]storyScene, count)
	out.ShotIDs = make([]string, count)
	if n > count {
		// Merge adjacent beats, retaining the entire source text for condensation.
		for i := range out.Scenes {
			start, end := i*n/count, (i+1)*n/count
			scene := src.Scenes[start]
			scene.Shot = i + 1
			for j := start + 1; j < end; j++ {
				scene.Narration += " " + src.Scenes[j].Narration
				if scene.Pick != nil { // the shots of a joined beat go on as its continuation
					scene.Pick = scene.Pick.with(src.ShotIDs[start], append(append(scene.Pick.spare(), src.ShotIDs[j]), src.Scenes[j].Pick.spare()...))
				}
			}
			out.Scenes[i], out.ShotIDs[i] = scene, src.ShotIDs[start]
		}
		return out, nil
	}
	// Prefer spare clean footage in this topic. If it runs out, cut back to
	// another verified shot from the original storyboard, never an unrelated topic.
	var spares []string
	for _, shot := range pool {
		if available[shot.ID] {
			if info, err := os.Stat(shot.FilePath); err == nil && info.Mode().IsRegular() {
				spares = append(spares, shot.ID)
			}
		}
		if len(spares) == count-n {
			break
		}
	}
	for i, scene := range src.Scenes {
		start, end := i*count/n, (i+1)*count/n
		words := strings.Fields(scene.Narration)
		parts := end - start
		for j := 0; j < parts; j++ {
			if j > 0 && scene.Pick != nil && scene.Show.NeedsShot() {
				next, id, err := out.Scenes[start+j-1].split()
				if err != nil {
					return storyboard{}, err
				}
				next.Shot, next.Narration = start+j+1, strings.Join(words[j*len(words)/parts:(j+1)*len(words)/parts], " ")
				out.Scenes[start+j], out.ShotIDs[start+j] = next, id
				continue
			}
			cut := scene
			cut.Shot = start + j + 1
			cut.Narration = strings.Join(words[j*len(words)/parts:(j+1)*len(words)/parts], " ")
			id := src.ShotIDs[i]
			if j > 0 && scene.Show.NeedsShot() {
				if len(spares) > 0 {
					id, spares = spares[0], spares[1:]
				} else {
					id = src.ShotIDs[(i+n/2+j-1)%n]
				}
			}
			out.Scenes[start+j], out.ShotIDs[start+j] = cut, id
		}
	}
	return out, nil
}
