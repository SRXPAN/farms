package db

import (
	"testing"
	"time"

	"farms/internal/orchestrator"
)

// In the evening the middle of the window is over, so every offer starts from «now»: the second video of a list
// must still get another place than the first.
func TestOffersOfOneListDoNotMeet(t *testing.T) {
	for _, clock := range []string{"08:00", "15:10", "18:32", "20:20", "20:58"} {
		local, err := time.ParseInLocation("2006-01-02 15:04", "2026-12-29 "+clock, Zone("Europe/Kyiv"))
		if err != nil {
			t.Fatal(err)
		}
		now := local.UTC()
		c := ChannelSlots{Status: "ACTIVE", WindowStart: "09:00", WindowEnd: "21:00", Timezone: "Europe/Kyiv", MaxPerDay: 2}
		var got []time.Time
		for range 5 {
			at, err := c.Free(orchestrator.ScheduleInput{}, now)
			if err != nil {
				t.Fatal(clock, err)
			}
			for _, other := range got {
				if at.Sub(other).Abs() < slotGap {
					t.Fatalf("%s: %s and %s", clock, at, other)
				}
			}
			got = append(got, at)
			c.Taken = append(c.Taken, TakenSlot{Status: "SCHEDULED", At: at})
		}
		days := map[string]int{}
		for _, at := range got {
			if day := at.In(Zone(c.Timezone)).Format(time.DateOnly); days[day] == c.MaxPerDay {
				t.Fatalf("%s: more than %d posts on %s", clock, c.MaxPerDay, day)
			} else {
				days[day]++
			}
		}
	}
}
