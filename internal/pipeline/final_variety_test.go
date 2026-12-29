package pipeline

import (
	"slices"
	"testing"

	"farms/internal/db"
	"farms/internal/staging"
	"farms/internal/verdict"
)

func filmOf(style string, types ...string) *finalInput {
	in := &finalInput{starts: map[int]int64{}}
	in.sb.Style = style
	for i, kind := range types {
		s := &staging.Show{Type: kind, By: staging.ByAuthor}
		switch kind {
		case "title":
			s.Type, s.Graphic = staging.Scheme, &staging.Graphic{Kind: staging.Title}
		case "number":
			s.Type, s.Graphic = staging.Scheme, &staging.Graphic{Kind: staging.Number}
		}
		in.sb.Scenes = append(in.sb.Scenes, storyScene{Show: s})
		in.starts[i+1] = int64(i) * 4000
	}
	return in
}

// The plan can always be broken by its author, so the finished film is looked at once more.
func TestAMonotonousFilmIsNotReady(t *testing.T) {
	host, reaction := staging.Host, staging.Reaction
	for name, c := range map[string]struct {
		in    *finalInput
		codes []string
		level string
		scene int
	}{
		"nine still scenes":       {filmOf(staging.Hosted, slices.Repeat([]string{host}, 9)...), []string{"same_view", "only_host"}, verdict.Must, 1},
		"a row after a picture":   {filmOf(staging.Mixed, staging.Shot, host, host, host, staging.Corner), []string{"same_view"}, verdict.Must, 2},
		"two in a row are fine":   {filmOf(staging.Mixed, staging.Shot, host, host, staging.Corner), nil, "", 0},
		"a storyteller who moves": {filmOf(staging.Hosted, host, "title", host, reaction), []string{"only_host"}, verdict.Note, 0},
		"mixed without a picture": {filmOf(staging.Mixed, host, "title", host, reaction), []string{"only_host"}, verdict.Must, 0},
		"one scheme with data":    {filmOf(staging.Mixed, host, "number", host, reaction), nil, "", 0},
		"footage":                 {filmOf(staging.Shots, slices.Repeat([]string{staging.Shot}, 6)...), nil, "", 0},
	} {
		got := c.in.varietyFindings()
		var codes []string
		for _, f := range got {
			codes = append(codes, f.Code)
		}
		if !slices.Equal(codes, c.codes) || len(got) > 0 && (got[0].Level != c.level || got[0].Scene != c.scene || got[0].At != max(0, int64(c.scene-1)*4000)) {
			t.Errorf("%s: %+v", name, got)
		}
		if state := verdict.Judge(got).State; (state == verdict.Ready) != (c.level == "" || c.level == verdict.Note) {
			t.Errorf("%s: %s", name, state)
		}
	}
}

// Only an answer about the content of a picture counts. A frame that fits the screen says nothing about it.
func TestAPictureNobodyJudgedIsUnknown(t *testing.T) {
	yes, no := true, false
	for name, c := range map[string]struct {
		look db.ShotLook
		code string
	}{
		"nobody looked":     {db.ShotLook{}, "unlooked"},
		"only the crop":     {db.ShotLook{Crop: &yes}, "unlooked"},
		"something foreign": {db.ShotLook{Crop: &yes, Related: &yes, Found: []string{"logo"}}, "foreign_shot"},
		"another subject":   {db.ShotLook{Crop: &yes, Related: &no}, "unrelated"},
		"looked at":         {db.ShotLook{Crop: &yes, Related: &yes}, ""},
	} {
		in := filmOf(staging.Shots, staging.Shot)
		in.shots = []db.FootageState{{TopicShot: db.TopicShot{ID: "s1", Look: c.look}}}
		in.m.Cuts = append(in.m.Cuts, renderCut{Shot: "s1", Scene: 1})
		got := in.shotFindings()
		if c.code == "" != (len(got) == 0) || c.code != "" && got[0].Code != c.code {
			t.Errorf("%s: %+v", name, got)
		}
		if c.code != "" && verdict.Judge(got).State == verdict.Ready {
			t.Errorf("%s: approved", name)
		}
	}
}
