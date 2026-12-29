package server

import (
	"errors"
	"time"

	"farms/internal/db"
)

const wallLayout = "2006-01-02T15:04"

func channelZone(name string) *time.Location {
	return db.Zone(name)
}

// channelTime reads the time a person has chosen in the zone of the channel, never in the one of the browser.
func channelTime(wall, zone string) (time.Time, error) {
	t, err := time.ParseInLocation(wallLayout, wall, channelZone(zone))
	if err != nil {
		return time.Time{}, errors.New("вкажіть день і час публікації")
	}
	if t.Format(wallLayout) != wall { // the clocks jump over this hour in spring
		return time.Time{}, errors.New("такого часу в цей день немає: годинник переводять уперед. Виберіть іншу годину")
	}
	if first := t.Add(-time.Hour); first.Format(wallLayout) == wall { // an autumn hour comes twice, the first one counts
		t = first
	}
	return t.UTC(), nil
}
