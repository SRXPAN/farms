package server

import (
	"database/sql"
	"errors"
	"net/http"
	"time"

	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/outbox"
)

func (s *Server) calendarMoveRoutes() {
	s.mux.HandleFunc("POST /api/publications/{id}/reschedule", s.handleReschedulePublication)
	s.mux.HandleFunc("POST /api/publications/{id}/cancel", s.handleCancelPublication)
}

// calendarSlot carries its time as the channel sees it: a browser in another country must not move it to another day.
type calendarSlot struct {
	db.Slot
	Timezone string `json:"timezone"`
	Local    string `json:"local"`
}

// calendarWeek returns seven days from the given date, each post on the date of its own channel.
func (s *Server) calendarWeek(w http.ResponseWriter, r *http.Request, from string) {
	day, err := time.Parse(time.DateOnly, from)
	if err != nil {
		invalid(w)
		return
	}
	brands, err := s.opts.Store.ListBrands(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, errors.New("календар недоступний"))
		return
	}
	zone := map[string]*time.Location{}
	for _, b := range brands {
		zone[b.ID] = channelZone(b.TargetTimezone)
	}
	// No zone is further than fourteen hours from UTC.
	slots, err := s.opts.Store.Calendar(r.Context(), day.Add(-14*time.Hour), day.AddDate(0, 0, 7).Add(14*time.Hour))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, errors.New("календар недоступний"))
		return
	}
	last, out := day.AddDate(0, 0, 7).Format(time.DateOnly), []calendarSlot{}
	for _, p := range slots {
		at, err := db.ParseTime(p.Scheduled)
		loc := zone[p.BrandID]
		if err != nil || loc == nil {
			continue
		}
		local := at.In(loc)
		if date := local.Format(time.DateOnly); date >= from && date < last {
			out = append(out, calendarSlot{p, loc.String(), local.Format(wallLayout)})
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// handleCancelPublication takes one waiting post out of the plan. The video and a ready folder stay where they are.
func (s *Server) handleCancelPublication(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		ExpectedAt string `json:"expected_at"` // the time the person has seen
	}
	if !models.IsValidSafeID(id) || decodeJSON(r, &body) != nil || body.ExpectedAt == "" {
		invalid(w)
		return
	}
	err := s.opts.Store.CancelPost(r.Context(), id, body.ExpectedAt, time.Now())
	if errors.Is(err, db.ErrPostGone) {
		writeErr(w, http.StatusConflict, err)
		return
	}
	if err != nil {
		s.opts.Logger.Warn("зняття публікації з розкладу", "pub_id", id, "err", err)
		writeErr(w, http.StatusInternalServerError, errors.New("не вдалося зняти публікацію з розкладу, вона лишилася на місці"))
		return
	}
	s.feed.add("info", "Публікацію знято з розкладу")
	writeJSON(w, http.StatusOK, map[string]string{"id": id, "status": "CANCELLED"})
}

// handleReschedulePublication moves one post that has not gone out yet to another time of the same channel (UX7).
func (s *Server) handleReschedulePublication(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !models.IsValidSafeID(id) {
		invalid(w)
		return
	}
	var body struct {
		Local       string `json:"local"`        // the new time in the zone of the channel
		ScheduledAt string `json:"scheduled_at"` // the same as an exact moment
		ExpectedAt  string `json:"expected_at"`
		AccountID   string `json:"account_id"`
	}
	if decodeJSON(r, &body) != nil || body.Local == "" && body.ScheduledAt == "" {
		invalid(w)
		return
	}
	next, err := time.Parse(time.RFC3339, body.ScheduledAt)
	if body.Local == "" && err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("некоректний формат дати"))
		return
	}
	now := time.Now().UTC()
	var refused error // what the person can fix; everything else is a failure of the farm
	no := func(err error) error { refused = err; return err }
	err = s.opts.Store.WithWriteTx(r.Context(), func(c *sql.Conn) error {
		var status, currentAt, accountID string
		err := c.QueryRowContext(r.Context(), `SELECT status, scheduled_at, account_id FROM publications WHERE id=?`, id).
			Scan(&status, &currentAt, &accountID)
		if errors.Is(err, sql.ErrNoRows) {
			return no(errors.New("публікацію не знайдено"))
		}
		if err != nil {
			return err
		}
		if status != "SCHEDULED" && status != "EXPORTED" {
			return no(errors.New("можна перенести лише те, що ще чекає на вихід"))
		}
		if body.AccountID != "" && body.AccountID != accountID {
			return no(errors.New("зміна каналу потребує окремого дозволу"))
		}
		if body.ExpectedAt != "" && currentAt != body.ExpectedAt {
			return no(errors.New("час уже змінили в іншому місці, оновіть календар"))
		}
		slots, err := db.ReadChannelSlots(r.Context(), c, accountID)
		if err != nil {
			return err
		}
		if body.Local != "" {
			if next, err = channelTime(body.Local, slots.Timezone); err != nil {
				return no(err)
			}
		}
		if err := slots.Problem(next, now, id); err != nil {
			return no(err)
		}
		_, err = c.ExecContext(r.Context(), `UPDATE publications SET scheduled_at=?, updated_at=? WHERE id=? AND status IN ('SCHEDULED','EXPORTED')`,
			db.FormatTime(next), db.FormatTime(now), id)
		if err != nil {
			return err
		}
		// The folder of a post that still waits may stay after an export that was cut off.
		return outbox.Move(s.opts.Root, db.PublicationDetail{Publication: db.Publication{ID: id, AccountID: accountID, ScheduledAt: currentAt},
			TargetTimezone: slots.Timezone}, db.FormatTime(next))
	})
	if refused != nil {
		writeErr(w, http.StatusConflict, refused)
		return
	}
	if err != nil {
		s.opts.Logger.Warn("перенесення публікації", "pub_id", id, "err", err)
		writeErr(w, http.StatusInternalServerError, errors.New("не вдалося перенести публікацію, її час не змінився"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": id, "scheduled_at": db.FormatTime(next)})
}
