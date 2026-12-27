package pipeline

import "testing"

func TestMoveCutsFollowsTheRenderer(t *testing.T) {
	m, _ := montage([]segment{{ShotID: "a", DurationMs: 3100, SourceMs: 5000}, {ShotID: "b", DurationMs: 2000, SourceMs: 2100}}, storyVoice{seconds: 5.1}, "m", "en")
	m.moveCuts([]int64{3000, 2099}) // the length must not change
	m.moveCuts([]int64{5100})
	if m.Cuts[0].End != 3100 {
		t.Fatal("a wrong answer was accepted", m.Cuts)
	}
	m.moveCuts([]int64{3000, 2100})
	if a, b := m.Cuts[0], m.Cuts[1]; a.End != 3000 || a.Limit != 90 || b.Start != 3000 || b.First != 90 || b.End != 5100 || b.Limit != 153 || b.SourceEnd != 2100 || b.Loop {
		t.Fatal(a, b)
	}
}
