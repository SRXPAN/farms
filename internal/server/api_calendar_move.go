package server

import (
	"database/sql"
	"errors"
	"net/http"
	"time"

	"farms/internal/db"
	"farms/internal/models"
)

func (s *Server) calendarMoveRoutes() {
	s.mux.HandleFunc("POST /api/publications/{id}/reschedule", s.handleReschedulePublication)
}

// handleReschedulePublication atomically moves an eligible scheduled/exported publication slot after server-side validation (UX7).
func (s *Server) handleReschedulePublication(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !models.IsValidSafeID(id) {
		invalid(w)
		return
	}
	var body struct {
		ScheduledAt string `json:"scheduled_at"`
		ExpectedAt  string `json:"expected_at"`
		AccountID   string `json:"account_id"`
	}
	if decodeJSON(r, &body) != nil || body.ScheduledAt == "" {
		invalid(w)
		return
	}
	nextTime, err := time.Parse(time.RFC3339, body.ScheduledAt)
	if err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("некоректний формат дати"))
		return
	}
	now := time.Now().UTC()
	if nextTime.Before(now.Add(-2 * time.Minute)) {
		writeErr(w, http.StatusConflict, errors.New("не можна перенести публікацію в минуле"))
		return
	}

	var updatedAt string
	err = s.opts.Store.WithWriteTx(r.Context(), func(c *sql.Conn) error {
		var status, currentAt, accountID string
		qErr := c.QueryRowContext(r.Context(), `SELECT status, scheduled_at, account_id FROM publications WHERE id=?`, id).
			Scan(&status, &currentAt, &accountID)
		if errors.Is(qErr, sql.ErrNoRows) {
			return errors.New("публікацію не знайдено")
		}
		if qErr != nil {
			return qErr
		}
		if status != "SCHEDULED" && status != "EXPORTED" {
			return errors.New("можна перенести лише заплановані або підготовлені пакети")
		}
		if body.AccountID != "" && body.AccountID != accountID {
			return errors.New("зміна каналу потребує окремого дозволу")
		}
		if body.ExpectedAt != "" && currentAt != body.ExpectedAt {
			return errors.New("слот уже змінено, оновіть календар")
		}
		var conflict int
		if err := c.QueryRowContext(r.Context(), `SELECT count(*) FROM publications
 WHERE account_id=? AND id<>? AND status IN ('SCHEDULED','EXPORTED','PUBLISHING')
 AND abs(unixepoch(scheduled_at)-unixepoch(?))<1800`, accountID, id, db.FormatTime(nextTime)).Scan(&conflict); err != nil {
			return err
		}
		if conflict > 0 {
			return errors.New("у цьому каналі вже є публікація поруч (менше 30 хв)")
		}
		updatedAt = db.FormatTime(nextTime)
		_, err := c.ExecContext(r.Context(), `UPDATE publications SET scheduled_at=?, updated_at=? WHERE id=? AND status IN ('SCHEDULED','EXPORTED')`,
			updatedAt, db.FormatTime(now), id)
		return err
	})
	if err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": id, "scheduled_at": updatedAt})
}
