package pipeline

import (
	"strings"
	"testing"

	"farms/internal/db"
)

func TestProducerTrialWriter(t *testing.T) {
	for _, arm := range []string{"A", "B"} {
		t.Run(arm, func(t *testing.T) {
			f := newMoneyFarm(t, func(prompt string, call int) string {
				ending := "."
				if strings.Contains(prompt, "direct question ending") {
					ending = "?"
				}
				return strings.Replace(storyReply("City landscape", plainCaption, 7), "change everything", "change everything"+ending, 1)
			})
			ctx := t.Context()
			gen, err := f.orderStories(ctx, f.topic.ID, 1, StoryOrder{Hold: true, Count: 1, Angle: "Changes in the city", trialArm: arm, Preset: db.GeoPreset(40)})
			if err != nil || len(gen.Created) != 1 {
				t.Fatal(err, gen)
			}
			var hook string
			if err = f.Store.Reader().QueryRowContext(ctx, "SELECT json_extract(script_json,'$.hook_text') FROM variants WHERE id=?", gen.Created[0]).Scan(&hook); err != nil || db.HookArm(hook) != arm {
				t.Fatal(err, hook)
			}
		})
	}
}
