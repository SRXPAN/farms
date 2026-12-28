package pipeline

import (
	"context"
	"errors"
)

// WriteProducerOrder uses the normal footage-first writer. The producer
// never calls Scout or the render/publish pass and never falls back to cloud.
func WriteProducerOrder(ctx context.Context, o PassOptions, brand, id string) (string, error) {
	ep, hybrid := o.Config.LocalLLM()
	if !hybrid {
		ep = o.Config.PrimaryLLM()
	}
	if !ep.IsLocal() {
		return "", errors.New("Для цього завдання підключіть локальну модель без платного резерву.")
	}
	var variant string
	err := withLockedEngine(ctx, o, func(e *Engine, _ string) error {
		var err error
		variant, err = e.writeProducerOrder(ctx, brand, id)
		return err
	})
	return variant, err
}

func (e *Engine) writeProducerOrder(ctx context.Context, brand, id string) (string, error) {
	job, row, err := e.Store.BeginProducerOrder(ctx, brand, id, e.now())
	if err != nil {
		return "", err
	}
	if job.Variant != "" {
		return job.Variant, nil
	}
	gen, err := e.orderStories(ctx, row.TopicID, 1, StoryOrder{producerID: id, destination: row.Account, trialArm: job.TrialArm, Hold: true, Count: 1, Angle: row.Angle, Preset: job.Preset})
	if err == nil && len(gen.Created) == 1 {
		return gen.Created[0], nil
	}
	if err == nil {
		err = errors.New("Сценарій не створено.")
	}
	return "", errors.Join(err, e.Store.FailProducerOrder(context.WithoutCancel(ctx), brand, id))
}
