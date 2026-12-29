package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"

	"farms/internal/db"
	"farms/internal/qc"
	"farms/internal/verdict"
)

// FinalReport is what a decision keeps about the check of one file.
type FinalReport struct {
	verdict.Verdict
	Critic string `json:"critic"` // the model that has read the film, empty when nobody did
	Frames int    `json:"frames"` // how many full pictures were compared
	Fixes  int    `json:"fixes"`  // automatic attempts before this answer
	Usage  string `json:"usage"`  // cost of the model calls of this video so far
	// Series is what the video repeats from the earlier ones of its brand, nil in the checks made before it.
	Series *SeriesReport `json:"series,omitempty"`
}

var errFileMoved = errors.New("файл ролика змінився під час перевірки")

// examine checks one finished video of the new route. The answer is about exactly this file, this script and this
// evidence. mend may send the video to a repair: then there is no decision, and the reviewer is not asked about a
// film that will change.
func (e *Engine) examine(ctx context.Context, v db.Variant, m renderManifest, rep qc.Report, mend func(FinalReport) (bool, error)) (FinalReport, *db.Decision, error) {
	var out FinalReport
	var sb topicStoryboard
	if err := json.Unmarshal([]byte(v.ScriptJSON), &sb); err != nil || v.VideoPath == nil {
		return out, nil, errors.New("немає сценарію або файлу ролика")
	}
	sum := db.FileSHA256(*v.VideoPath)
	in, err := e.readInput(ctx, v, sb, m)
	if err != nil {
		return out, nil, err
	}
	found := append(technical(rep), in.textFindings()...)
	cards, bad := in.graphicFindings()
	found = append(found, bad...)
	found = append(found, in.shotFindings()...)
	found = append(found, in.varietyFindings()...)
	found = append(found, in.pointingFindings()...)
	found = append(found, in.wornFindings()...)
	found = append(found, in.readingFindings()...)
	found = append(found, in.voiceFindings(e.Root, e.platformsOf(ctx, v.BrandID))...)
	found = append(found, in.stageFindings()...)
	if rep.Status() == db.QCPassed {
		paths := map[string]string{}
		for _, sh := range in.shots {
			paths[sh.ID] = filepath.FromSlash(sh.FilePath)
			if !filepath.IsAbs(paths[sh.ID]) {
				paths[sh.ID] = filepath.Join(e.Root, paths[sh.ID])
			}
		}
		film, err := fileReport{}, error(nil)
		if cuts, cErr := fileCuts(sb, m, cards, paths); cErr != nil {
			err = cErr
		} else {
			film, err = e.inspectFile(ctx, v, m, cuts, voiceFile(*v.VideoPath))
		}
		if ctx.Err() != nil {
			return out, nil, ctx.Err()
		}
		must := map[int]bool{}
		for _, s := range m.Stage {
			must[s.Scene] = s.Must
		}
		out.Frames = film.Frames
		found = append(found, fileFindings(film, must)...)
		if err != nil {
			found = append(found, notCompared(err)...)
		}
	} else {
		found = append(found, notCompared(errors.New("файл не пройшов технічної перевірки"))...)
	}
	out.Verdict = verdict.Judge(found)
	if gone, err := mend(out); gone || err != nil {
		return out, nil, err
	}
	remarks, model, err := e.reviewFilm(ctx, in)
	if ctx.Err() != nil {
		return out, nil, ctx.Err()
	}
	if err != nil {
		remarks = []verdict.Finding{noReview(err)}
	}
	out.Critic, out.Verdict = model, verdict.Judge(append(found, remarks...))
	if sum == "" || sum != db.FileSHA256(*v.VideoPath) {
		return out, nil, errFileMoved
	}
	out.Fixes = len(repairsOf(v).Repairs)
	out.Series = e.series(ctx, in)
	if usage, err := e.Store.VideoUsage(ctx, v.ID); err == nil {
		out.Usage = usage.String()
	}
	_, evidence, err := e.Store.VideoTexts(ctx, v.ID)
	if err != nil {
		return out, nil, err
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return out, nil, err
	}
	return out, &db.Decision{Video: sum, Script: db.TextHash(v.ScriptJSON), Evidence: evidence, Rules: out.Rules, State: out.State, Score: out.Score, Checked: out.Checked, Report: raw}, nil
}

// notCompared says which parts of the score nobody has looked at in the file.
func notCompared(err error) (out []verdict.Finding) {
	for _, c := range []string{verdict.Shots, verdict.Voice, verdict.Captions, verdict.Layout} {
		f := finding(verdict.Unknown, c, "not_compared", 0, 0, "Готовий файл не звірено з планом: "+err.Error(), "Повтори перевірку")
		f.By = "file"
		out = append(out, f)
	}
	return out
}

// stateNames are the words of the owner for a decision.
var stateNames = map[string]string{verdict.Ready: "готовий до схвалення", verdict.Fix: "потрібне точкове виправлення", verdict.Review: "потрібен перегляд сцен",
	verdict.Stop: "зупинено", verdict.Unchecked: "не перевірено"}

func (r FinalReport) hint() qc.Check {
	text := fmt.Sprintf("%s, %d балів із %d перевірених", stateNames[r.State], r.Score, r.Checked)
	if len(r.Findings) > 0 {
		text += ". " + r.Findings[0].Why
	}
	return qc.Check{Name: "final", OK: r.State == verdict.Ready, Detail: text}
}
