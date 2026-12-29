package pipeline

import (
	"fmt"

	"farms/internal/staging"
	"farms/internal/verdict"
)

// maxSameView is how many scenes in a row may be told by the host standing the same way.
const maxSameView = 2

// varietyFindings names what a viewer gets tired of: the host alone for a long time, and a video that shows nothing but
// its host and words. A picture is footage or a drawing of something, a card with a phrase is not one.
func (in *finalInput) varietyFindings() (out []verdict.Finding) {
	if !in.sb.planned() || len(in.sb.Scenes) <= maxSameView {
		return nil
	}
	run, pictures := 0, 0
	for i := range in.sb.Scenes {
		s := in.sb.Scenes[i].Show
		if s.NeedsShot() || s.Type == staging.Scheme && s.Graphic != nil && s.Graphic.Kind != staging.Title && s.Graphic.Kind != staging.Quote {
			pictures++
		}
		if s == nil || s.Type != staging.Host {
			run = 0
			continue
		}
		if run++; run == maxSameView+1 {
			first := i + 1 - maxSameView
			long := run
			for k := i + 1; k < len(in.sb.Scenes) && in.sb.Scenes[k].Show != nil && in.sb.Scenes[k].Show.Type == staging.Host; k++ {
				long++
			}
			out = append(out, finding(verdict.Must, verdict.Shots, "same_view", first, in.starts[first],
				fmt.Sprintf("Ведучий стоїть однаково %d сцени поспіль", long), "Додай кадр, схему, діалог або крупний план у ці сцени"))
		}
	}
	if pictures == 0 {
		level := verdict.Must
		if in.sb.Style == staging.Hosted { // the owner or the genre has asked for a storyteller
			level = verdict.Note
		}
		out = append(out, finding(level, verdict.Shots, "only_host", 0, 0, "У ролику немає жодного кадру чи схеми, лише ведучий і слова", "Додай хоча б один кадр або схему до головної думки"))
	}
	return out
}
