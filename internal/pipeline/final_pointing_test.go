package pipeline

import (
	"testing"

	"farms/internal/staging"
)

// H2 of the pilot of R8 opened with «Перед вами дві старі карти» and showed the host alone. It was called ready.
func TestLineThatPointsNeedsAPicture(t *testing.T) {
	for _, c := range []struct {
		line, show string
		found      bool
	}{
		{"Перед вами дві старі карти одного краю. Чому кордони на них різні?", staging.Host, true},
		{"Погляньте на цю лінію: вона не пряма.", staging.Host, true},
		{"In this picture the river is new.", staging.Host, true},
		{"Перед вами дві старі карти одного краю.", staging.Shot, false},
		{"Подивіться на узбіччя: близькі предмети пролітають швидше.", staging.Corner, false},
		{"На цій схемі межа йде річкою.", staging.Scheme, false},
		{"Смужки на екрані немає: розробники її просто прибрали.", staging.Host, false},
		{"Тож спершу дивіться на рік у куті, а вже потім на лінії.", staging.Host, false},
	} {
		in := finalInput{sb: topicStoryboard{Scenes: []storyScene{{Narration: c.line, Show: &staging.Show{Type: c.show}}}}, starts: map[int]int64{1: 0}}
		if got := in.pointingFindings(); (len(got) == 1) != c.found {
			t.Errorf("%s [%s]: %v", c.line, c.show, got)
		}
	}
	old := finalInput{sb: topicStoryboard{Scenes: []storyScene{{Narration: "Перед вами місто."}}}}
	if got := old.pointingFindings(); got != nil {
		t.Error("a video without a plan of its scenes is all footage", got)
	}
}
