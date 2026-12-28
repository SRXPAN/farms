package db

import (
	"context"
	"encoding/json"
	"strings"
	"time"
	"unicode"
)

type ProducerTrial struct {
	ID         string         `json:"id"`
	Created    string         `json:"created"`
	Protocol   TrialProtocol  `json:"protocol"`
	Members    []TrialMember  `json:"members"`
	Losses     map[string]int `json:"losses"`
	Deviations map[string]int `json:"deviations"`
}

type TrialMember struct {
	Order       string `json:"order"`
	Pair        int    `json:"pair"`
	Arm         string `json:"arm"`
	Genre       string `json:"genre"`
	Day         string `json:"day"`
	Account     string `json:"account"`
	Variant     string `json:"variant"`
	Publication string `json:"publication"`
	Hook        string `json:"hook"`
	Actual      string `json:"actual"`
	Status      string `json:"status"`
	Loss        string `json:"loss"`
	Deviation   string `json:"deviation"`
}

// The randomized feature is the ending of the title hook, not the spoken audio.
func HookArm(hook string) string {
	text := strings.TrimSpace(hook)
	if strings.IndexFunc(text, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) < 0 {
		return ""
	}
	if strings.HasSuffix(text, "?") || strings.HasSuffix(text, "？") {
		return "B"
	}
	if strings.HasSuffix(text, ".") && !strings.ContainsAny(text, "?？") {
		return "A"
	}
	return ""
}

// Prefer an actual public release over pending attempts, once per assignment.
// Read only the immutable snapshot, never the current editable script.
const trialReportSQL = `SELECT t.id,t.created_at,t.protocol,a.order_id,a.pair_no,a.arm,a.genre,a.day,o.account_id,
 coalesce(o.variant_id,''),o.state,coalesce(v.qc_status,''),coalesce(p.id,''),coalesce(p.status,''),
 coalesce(p.account_id,''),coalesce(p.published_at,''),coalesce(p.studio_visibility,''),coalesce(s.hook,''),coalesce(m.genre,'')
 FROM producer_trials t JOIN producer_arms a ON a.trial_id=t.id JOIN producer_orders o ON o.id=a.order_id AND o.brand_id=t.brand_id
 LEFT JOIN variants v ON v.id=o.variant_id
 LEFT JOIN publications p ON p.id=(SELECT x.id FROM publications x WHERE x.variant_id=o.variant_id
 ORDER BY (x.status='PUBLISHED' AND x.studio_visibility='public') DESC,(x.status='PUBLISHED') DESC,
 (x.status NOT IN ('CANCELLED','SUPERSEDED','FAILED')) DESC,x.published_at,x.id LIMIT 1)
 LEFT JOIN publication_snapshot s ON s.publication_id=p.id AND s.legacy=0
 LEFT JOIN publication_make m ON m.publication_id=p.id
 WHERE t.brand_id=? ORDER BY t.created_at DESC,t.id,a.pair_no,a.arm`

func (s *Store) ProducerTrials(ctx context.Context, brand string, now time.Time) ([]ProducerTrial, error) {
	rows, err := s.reader.QueryContext(ctx, trialReportSQL, brand)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []ProducerTrial{}
	for rows.Next() {
		var id, created, raw, state, qc, status, account, posted, visibility, genre string
		var m TrialMember
		if err = rows.Scan(&id, &created, &raw, &m.Order, &m.Pair, &m.Arm, &m.Genre, &m.Day, &m.Account, &m.Variant, &state, &qc, &m.Publication, &status, &account, &posted, &visibility, &m.Hook, &genre); err != nil {
			return nil, err
		}
		if len(list) == 0 || list[len(list)-1].ID != id {
			t := ProducerTrial{ID: id, Created: created, Losses: map[string]int{"A": 0, "B": 0}, Deviations: map[string]int{"A": 0, "B": 0}}
			if err = json.Unmarshal([]byte(raw), &t.Protocol); err != nil {
				return nil, err
			}
			list = append(list, t)
		}
		t := &list[len(list)-1]
		loc, err := time.LoadLocation(t.Protocol.Timezone)
		if err != nil {
			return nil, err
		}
		m.Status = state
		if m.Publication != "" {
			m.Actual = HookArm(m.Hook)
			m.Status = status
			switch {
			case m.Actual == "":
				m.Deviation = "Форма вступу невідома"
			case m.Actual != m.Arm:
				m.Deviation = "Інша форма вступу"
			case account != m.Account:
				m.Deviation = "Інший канал"
			case genre != "" && m.Genre != "" && genre != m.Genre:
				m.Deviation = "Інший жанр"
			}
		}
		switch {
		case state == "cancelled":
			m.Loss = "Завдання скасовано"
		case state == "failed":
			m.Loss = "Сценарій не створено"
		case qc == "FAILED":
			m.Loss = "Відхилено QC"
		case status == "PUBLISHED":
			at, e := ParseTime(posted)
			if visibility != "public" || e != nil {
				m.Loss = "Немає підтвердженого публічного виходу"
			} else if m.Day != at.In(loc).Format(time.DateOnly) {
				m.Loss = "Вихід поза запланованим днем"
			}
		case now.In(loc).Format(time.DateOnly) > m.Day:
			m.Loss = "Пропущено слот"
		case status == "FAILED" || status == "CANCELLED" || status == "SUPERSEDED":
			m.Loss = "Публікація не відбулася"
		}
		if m.Loss != "" {
			t.Losses[m.Arm]++
		}
		if m.Deviation != "" {
			t.Deviations[m.Arm]++
		}
		t.Members = append(t.Members, m)
	}
	return list, rows.Err()
}
