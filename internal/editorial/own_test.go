package editorial

import (
	"slices"
	"strings"
	"testing"
)

func TestSentences(t *testing.T) {
	for text, want := range map[string][]string{
		"One. Two?  Three!": {"One.", "Two?", "Three!"},
		"Ціна 3.5 грн. Беремо, напр. хліб.":       {"Ціна 3.5 грн.", "Беремо, напр. хліб."},
		"Назва без крапки\nДругий рядок\n\n---\n": {"Назва без крапки", "Другий рядок"},
		"«Чому?» Бо так…":                         {"«Чому?»", "Бо так…"},
		"  \n *** ":                               nil,
	} {
		if got := Sentences(text); !slices.Equal(got, want) {
			t.Errorf("%q: %q", text, got)
		}
	}
	if CheckOwn(" \n") == nil || CheckOwn(strings.Repeat("слово ", 1200)) == nil || CheckOwn("Привіт.") != nil {
		t.Error("the limits of a text are wrong")
	}
}

// Both ends of the platform presets are reached by a real voice, and the wizard shows the same limits.
func TestMeasureOwn(t *testing.T) {
	for _, lang := range []string{"uk-UA", "en-US", "de-DE", "xx-XX"} {
		w := OwnWords(lang, 0)
		if _, _, err := MeasureOwn(lang, 0, w[0]-1, 1); err == nil {
			t.Error(lang, "too short a text passed")
		}
		if _, _, err := MeasureOwn(lang, 0, w[1]+1, 1); err == nil {
			t.Error(lang, "too long a text passed")
		}
		short, a, err1 := MeasureOwn(lang, 0, w[0], 3)
		long, b, err2 := MeasureOwn(lang, 0, w[1], 40)
		if err1 != nil || err2 != nil || a == b || short.Sec < 24 || long.Sec > 108 || long.Scenes[1] < 40 {
			t.Error(lang, a, short, err1, b, long, err2)
		}
	}
}

// No writer is ever offered the genre of an author, though its finished videos are read like the others.
func TestOwnIsHiddenFromWriters(t *testing.T) {
	if Valid(Own) {
		t.Error("a writer can be asked for the words of an author")
	}
	if g, ok := Find(Own); !ok || g.Title == "" {
		t.Error("a finished video has no name for its genre")
	}
	for _, g := range Genres() {
		if g.ID == Own {
			t.Error("the genre is listed")
		}
	}
}
