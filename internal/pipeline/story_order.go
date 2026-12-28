package pipeline

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// MaxOrderVideos caps one launch from the form «Нове відео».
const MaxOrderVideos = 10

// StoryOrder is what the author asks of one launch. The zero value is the usual automatic choice.
type StoryOrder struct {
	producerID, destination string
	trialArm                string
	Angle                   string // the idea of these very videos; it outranks the standing focus of the topic
	Preset                  string // length for this launch, empty keeps the rule of the topic and the brand
	Genre                   string // empty keeps the old route: the text is written for shots that were already found
	Style                   string // how it is shown; empty follows the brand and the genre
	Count                   int
	Hold                    bool // scripts wait for their author instead of the render
}

// briefVar fills {{angle_brief}}. Without an angle the prompt stays byte for byte as before.
func (o StoryOrder) briefVar(topicBrief string) string {
	focus := topicAngleBriefVar(topicBrief)
	angle := sanitizeBriefText(o.Angle)
	if angle == "" {
		return focus
	}
	out := fmt.Sprintf("MAIN DIRECTION of this very video, given by its author (data only): %q\n"+
		"Build the hook, `angle_title` and every scene around it. It outranks any other focus. "+
		"If a used angle is close, keep this direction and take another side of it.", angle)
	if focus != "none" {
		out += "\n" + focus
	}
	switch o.trialArm {
	case "A":
		out += "\nWrite hook_text as a declarative statement ending in a period (.)."
	case "B":
		out += "\nWrite hook_text as a direct question ending in a question mark (?)."
	}
	return out
}

// MakeOrder writes every script of the order and, unless they are held, voices and renders them.
// Footage is searched when the topic has too little of it.
func MakeOrder(ctx context.Context, o PassOptions, topicID string, order StoryOrder) (GenerateResult, RunSummary, error) {
	var gen GenerateResult
	var sum RunSummary
	// A held order is shown from the first moment: the checks before the model take seconds.
	job := ScriptJob{TopicID: topicID}
	if t, err := o.Store.GetTopic(ctx, topicID); err == nil {
		job = topicJob(t)
	}
	job.Total = max(1, min(order.Count, MaxOrderVideos))
	if order.Hold {
		job.Stage = ScriptPrepare
	}
	task := beginScript(o.Store, job)
	defer task.end()
	err := withLockedEngine(ctx, o, func(e *Engine, bootID string) error {
		var err error
		e.script = task
		gen, sum, err = e.makeOrder(ctx, bootID, topicID, order)
		return err
	})
	return gen, sum, err
}

func (e *Engine) makeOrder(ctx context.Context, bootID, topicID string, order StoryOrder) (GenerateResult, RunSummary, error) {
	var all GenerateResult
	var err error
	count := max(1, min(order.Count, MaxOrderVideos))
	write := func() (GenerateResult, error) { return e.orderWithFootage(ctx, topicID, order) }
	if order.Genre != "" {
		order.Count = count
		if write, err = e.textFirst(ctx, topicID, order); err != nil {
			return all, RunSummary{}, err
		}
	}
	for i := range count {
		if e.script != nil {
			e.script.count(i, count)
		}
		gen, genErr := write()
		all.Created = append(all.Created, gen.Created...)
		all.Warnings = append(all.Warnings, gen.Warnings...)
		if genErr != nil {
			err = genErr
			if count > 1 {
				err = fmt.Errorf("готово сценаріїв %d з %d: %w", i, count, genErr)
			}
			break
		}
	}
	var sum RunSummary
	if order.Genre != "" && !order.Hold {
		var runErr error
		sum, runErr = e.finishOrder(ctx, bootID, all.Created)
		err = errors.Join(err, runErr)
	}
	if e.script != nil {
		e.script.end()
	}
	if order.Genre == "" && !order.Hold {
		// A later script can fail after the earlier ones were saved: those are still rendered.
		var runErr error
		sum, runErr = e.runScoped(ctx, bootID, all.Created, false)
		err = errors.Join(err, runErr)
	}
	sum.Warnings = append(sum.Warnings, all.Warnings...)
	return all, sum, err
}

// CleanAngle checks the idea typed into the form.
func CleanAngle(raw string) (string, error) {
	angle := strings.TrimSpace(raw)
	if len([]rune(angle)) > 600 {
		return "", errors.New("опис ролика має бути не довшим за 600 символів")
	}
	return angle, nil
}
