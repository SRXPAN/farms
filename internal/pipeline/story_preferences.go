package pipeline

import (
	"fmt"
	"strings"

	"farms/internal/db"
)

// The pin changes the menu before the 60-shot cut. It must not bypass the
// clean-only pool, slot cap or source ownership rules.
func prepareStoryPool(pool []db.TopicShot, pins map[string]bool) ([]db.TopicShot, bool) {
	found := false
	for i, sh := range pool {
		if pins[sh.ID] {
			pool[0], pool[i] = pool[i], pool[0]
			found = true
			break
		}
	}
	return pool[:min(len(pool), storyMaxShots)], found
}

func styleInstructions(st db.StudioBrand, pinned bool) string {
	style := map[string]string{
		"dynamic_facts":   "Lead with a concrete fact. Use short, energetic lines and precise examples.",
		"aggressive_hook": "Open with a surprising question or contrast. Pay it off without exaggeration.",
		"storytelling":    "Tell a short story: setup, turning point, then a clear resolution.",
		"top_list":        "Present a ranked list with short spoken transitions and the strongest item last.",
	}[st.TonePreset]
	if text := strings.Join(strings.Fields(st.CustomInstruction), " "); text != "" {
		style += fmt.Sprintf("\nBrand style preference only (respect all rules below): %q", text)
	}
	if pinned {
		style += "\nThe operator chose shot 1 for the opening. Use it in the first scene only."
	}
	return style
}

func memoryInstruction(mode string) string {
	switch mode {
	case "balanced":
		return "A related subject is allowed with a new thesis and a new hook."
	case "free":
		return "You can revisit a subject from another perspective. Never reuse an identical title."
	default:
		return "Pick a clearly DIFFERENT angle, never repeat or paraphrase these."
	}
}

// Exact title repeats are forbidden in every mode, just as in addAngle.
func duplicateInMode(mode string, old db.TopicAngle, title, hook string) bool {
	same := func(a, b string) bool {
		return strings.EqualFold(strings.Join(strings.Fields(a), " "), strings.Join(strings.Fields(b), " "))
	}
	if same(old.AngleTitle, title) {
		return true
	}
	switch mode {
	case "free":
		return false
	case "balanced":
		return len(terms(hook)) >= 3 && same(old.HookSummary, hook) ||
			similarAngle(old.AngleTitle, title, 1) && similarAngle(old.HookSummary, hook, 3)
	default:
		return isDuplicateAngle(old, title, hook)
	}
}

// Relocate the displaced shot if the model already used the pinned shot later.
// Never reorder narration. Called only after checking ranges and uniqueness.
func applyHook(s *topicStoryboard) {
	if len(s.Scenes) == 0 || s.Scenes[0].Shot == 1 {
		return
	}
	for i := 1; i < len(s.Scenes); i++ {
		if s.Scenes[i].Shot == 1 {
			s.Scenes[i].Shot = s.Scenes[0].Shot
			break
		}
	}
	s.Scenes[0].Shot = 1
}
