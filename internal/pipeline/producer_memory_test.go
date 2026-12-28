package pipeline

import (
	"strings"
	"testing"
	"unicode/utf8"

	"farms/internal/db"
)

func TestProducerSeriesAngles(t *testing.T) {
	old := db.TopicAngle{AngleTitle: "Mira explores the river port", HookSummary: "How smart roadblocks trap fleeing players across highways"}
	h := db.StoryHistory{Angles: []db.TopicAngle{old}, Notes: []db.TopicMemory{
		{ProducerNote: db.ProducerNote{Revision: 1, Series: "Мости", Promise: "Show the old crossing"}, Last: old.AngleTitle},
		{ProducerNote: db.ProducerNote{Rejected: []string{"Smart roadblocks trap fleeing players across highways"}}},
	}}
	title, hook := "Mira studies the sea forecast", "Why smart roadblocks trap fleeing players on highways"
	if !duplicateInMode("strict", old, title, hook) || !rejectedAngle(h, title, hook) {
		t.Fatal("paraphrase passed")
	}
	hook = "Storms and floods change the city forecast"
	if duplicateInMode("strict", old, title, hook) || rejectedAngle(h, title, hook) {
		t.Fatal("a new thesis was rejected for a shared hero")
	}
	text := seriesMemory(h, "")
	for _, term := range []string{"Мости", "Show the old crossing", old.AngleTitle, h.Notes[1].Rejected[0]} {
		if !strings.Contains(text, term) {
			t.Fatal(text)
		}
	}
	h.Notes[0].Promise = strings.Repeat("ї", 1500)
	if text = seriesMemory(h, ""); len(text) > memoryBytes || !utf8.ValidString(text) {
		t.Fatal("invalid memory budget")
	}
}
