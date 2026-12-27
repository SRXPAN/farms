package pipeline

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"farms/internal/db"
	"farms/internal/llm"
)

type visionShot struct {
	N       int      `json:"n"`
	Tags    []string `json:"tags"`
	IsClean *bool    `json:"is_clean"`
	Found   []string `json:"found"`
	CropOK  *bool    `json:"crop_ok"`
	Related *bool    `json:"related"`
}

type visionResult struct {
	Shots []visionShot `json:"shots"`
}

// verdict keeps the three answers apart: foreign things on the picture, the vertical crop and the subject.
func (v visionShot) verdict(id string) db.ShotVerdict {
	look := db.ShotLook{Crop: v.CropOK, Related: v.Related}
	for _, thing := range v.Found {
		if slices.Contains([]string{"webcam", "hud", "captions", "logo"}, thing) && !slices.Contains(look.Found, thing) {
			look.Found = append(look.Found, thing)
		}
	}
	clean := *v.IsClean && len(look.Found) == 0 && (v.Related == nil || *v.Related)
	return db.ShotVerdict{ShotID: id, IsClean: clean, Tags: cleanTags(v.Tags), Look: look}
}

// tagPending asks about the shots nobody has looked at. pictures are the scenes a search was made for: a
// shot may belong to one of them and say nothing about the topic itself.
func (e *Engine) tagPending(ctx context.Context, t db.Topic, pictures []string, res *ScoutResult) error {
	sheets, err := e.Store.PendingVision(ctx, t.ID)
	if err != nil || len(sheets) == 0 {
		return err
	}
	prompt, err := llm.LoadPrompt(filepath.Join(e.Root, "config", "prompts"), "topic_vision_tag")
	if err != nil {
		return err
	}
	studio, err := e.Store.GetStudioBrand(ctx, t.BrandID)
	if err != nil {
		return err
	}
	for _, sh := range sheets {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := e.tagSheet(ctx, t, sh, prompt, pictures, res, studio.VisionFrames); err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("Vision · %d..%d · %v", sh.FirstN, sh.FirstN+sh.Count-1, err))
		}
		if len(sh.IDs) > 0 {
			res.Untagged += len(sh.IDs)
			res.Warnings = append(res.Warnings, fmt.Sprintf("Очікують повторної перевірки Vision %v", slices.Sorted(maps.Keys(sh.IDs))))
		}
	}
	return nil
}

func (e *Engine) tagSheet(ctx context.Context, t db.Topic, sh db.VisionSheet, prompt llm.LoadedPrompt, pictures []string, res *ScoutResult, frames int) error {
	// Keep the full set in vision_queue for retries with different settings.
	if len(sh.Paths) != 3 {
		return fmt.Errorf("потрібні початок, середина та кінець шотів")
	}
	paths, views := sh.Paths, "the first, middle and last moments"
	switch frames {
	case 1:
		paths, views = sh.Paths[1:2], "the middle"
	case 2:
		paths, views = []string{sh.Paths[0], sh.Paths[2]}, "the first and last moments"
	}
	var images []llm.Image
	for _, path := range paths {
		img, err := llm.ImageFromFile(path)
		if err != nil {
			return err
		}
		images = append(images, img)
	}
	// Persist a valid subset before asking only about omitted numbers. No cache of partial replies.
	for attempt := 0; attempt < 2 && len(sh.IDs) > 0; attempt++ {
		requested := fmt.Sprint(slices.Sorted(maps.Keys(sh.IDs)))
		reply, _, err := llm.CompleteJSON(ctx, e.LLM, llm.GenerateRequest{Brands: []string{t.BrandID},
			Prompt: prompt, Images: images, MaxSelfCorrections: 1,
			Vars: map[string]string{"topic": t.Query, "views": views, "first_n": fmt.Sprint(sh.FirstN), "last_n": fmt.Sprint(sh.FirstN + sh.Count - 1), "requested": requested, "wanted": wantedList(pictures)},
		}, func(r visionResult) (visionResult, error) {
			seen := map[int]bool{}
			if len(r.Shots) == 0 {
				return r, fmt.Errorf("потрібні номери %s", requested)
			}
			for _, v := range r.Shots {
				if seen[v.N] || sh.IDs[v.N] == "" || v.IsClean == nil {
					return r, fmt.Errorf("потрібні унікальні номери %s з is_clean", requested)
				}
				seen[v.N] = true
			}
			return r, nil
		})
		if err != nil {
			return err
		}
		var verdicts []db.ShotVerdict
		for _, v := range reply.Shots {
			verdicts = append(verdicts, v.verdict(sh.IDs[v.N]))
		}
		if err := e.Store.ApplyShotVerdicts(ctx, verdicts); err != nil {
			return err
		}
		for i, v := range reply.Shots {
			delete(sh.IDs, v.N)
			if verdicts[i].IsClean {
				res.Clean++
			} else {
				res.Rejected++
			}
		}
	}
	return nil
}

func wantedList(pictures []string) string {
	var out []string
	for _, p := range pictures {
		if p = strings.Join(strings.Fields(p), " "); p != "" && len(out) < 12 {
			out = append(out, fmt.Sprintf("%q", p))
		}
	}
	if len(out) == 0 {
		return "none"
	}
	return strings.Join(out, ", ")
}

func cleanTags(tags []string) []string {
	out := make([]string, 0, 6)
	for _, tag := range tags {
		if tag = strings.ToLower(strings.TrimSpace(tag)); tag != "" && len(tag) <= 32 && len(out) < 6 {
			out = append(out, tag)
		}
	}
	return out
}
