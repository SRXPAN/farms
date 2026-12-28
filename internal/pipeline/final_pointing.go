package pipeline

import (
	"regexp"

	"farms/internal/staging"
	"farms/internal/verdict"
)

// pointing are words that only make sense next to a picture. A bare «на екрані» is left out: it may be the screen of
// the story, as in «смужки на екрані немає».
var pointing = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:перед вами|(?:по)?гляньте на|подивіться на|(?:на|у|в) (?:цьому|цій) (?:кадрі|фото|знімку|схемі|карті|картинці|малюнку|графіку)` +
	`|in this (?:picture|photo|shot|chart|map)|right here on (?:the )?screen|look at (?:this|these))(?:[^\p{L}]|$)`)

// pointingFindings looks for a line that shows the viewer something while the host stands alone in the frame.
func (in *finalInput) pointingFindings() (out []verdict.Finding) {
	for i, sc := range in.sb.Scenes {
		if sc.Show == nil || sc.Show.NeedsShot() || sc.Show.Type == staging.Scheme || !pointing.MatchString(sc.said()) {
			continue
		}
		out = append(out, finding(verdict.Must, verdict.Shots, "points_at_nothing", i+1, in.starts[i+1],
			"Репліка показує на картинку, а в кадрі лише ведучий", "Додай у сцену кадр чи схему або перепиши репліку"))
	}
	return out
}
