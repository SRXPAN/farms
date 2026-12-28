package db

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Count a scheduled release against its own reservation first. Overruns still
// consume capacity. The reservation rules match feed capacity for local days.
const planOccupancy = `WITH claims(account,source,n) AS (
 SELECT a.id,'src_'||t.id,t.posts_per_day FROM topics t JOIN platform_accounts a ON a.brand_id=t.brand_id
 WHERE t.brand_id=?1 AND ((t.id GLOB 'top_feed_*' AND t.created_at>=?2 AND t.created_at<?3)
 OR (t.id NOT GLOB 'top_feed_*' AND t.autopilot_enabled=1))
 UNION ALL
 SELECT account_id,'src_'||topic_id,1 FROM producer_orders
 WHERE brand_id=?1 AND slot_at>=?2 AND slot_at<?3 AND state IN ('queued','writing','draft') AND id!=?4
 UNION ALL
 SELECT p.account_id,c.source_id,count(*) FROM publications p JOIN platform_accounts a ON a.id=p.account_id
 JOIN variants v ON v.id=p.variant_id JOIN source_clips c ON c.id=v.clip_id
 WHERE a.brand_id=?1 AND p.status NOT IN ('SUPERSEDED','FAILED','CANCELLED')
 AND p.scheduled_at>=?2 AND p.scheduled_at<?3 GROUP BY p.account_id,c.source_id
)
SELECT account,source,max(n) FROM claims GROUP BY account,source`

func planDays(now time.Time, goal ProducerGoal) ([]time.Time, error) {
	loc, err := time.LoadLocation(goal.Timezone)
	if err != nil {
		return nil, err
	}
	local := now.In(loc)
	var days []time.Time
	for i := 1; i <= 8; i++ {
		days = append(days, time.Date(local.Year(), local.Month(), local.Day()+i, 0, 0, 0, 0, loc))
	}
	return days, nil
}

func availableRows(ctx context.Context, q goalReader, brand string, v GoalView, days []time.Time, pins map[string]PlanRow) ([]PlanRow, map[string]bool, error) {
	rows := []PlanRow{}
	busy := map[string]bool{}
	for i, day := range days[:7] {
		if i >= v.Goal.Days || v.Daily == 0 {
			break
		}
		date := day.Format(time.DateOnly)
		used := map[string]int{}
		claims, err := q.QueryContext(ctx, planOccupancy, brand, FormatTime(day), FormatTime(days[i+1]), "")
		if err != nil {
			return nil, nil, err
		}
		for claims.Next() {
			var id, src string
			var n int
			if err = claims.Scan(&id, &src, &n); err != nil {
				claims.Close()
				return nil, nil, err
			}
			used[id] += n
			if n > 0 && strings.HasPrefix(src, "src_") {
				busy[strings.TrimPrefix(src, "src_")] = true
			}
		}
		claims.Close()
		if err = claims.Err(); err != nil {
			return nil, nil, err
		}
		left := v.Goal.Daily
		var free []PlanRow
		for _, ch := range v.Channels {
			if !slices.Contains(v.Goal.Channels, ch.ID) {
				continue
			}
			left -= used[ch.ID]
			for k := 1; k <= min(ch.Limit-used[ch.ID], v.Daily); k++ {
				key := fmt.Sprintf("%s/%s/%04d", date, ch.ID, k)
				free = append(free, PlanRow{Key: key, Day: date, Account: ch.ID, Channel: ch.Handle + " · " + ch.Platform})
			}
		}
		// Round-robin across channels, giving previously pinned slots priority.
		slices.SortStableFunc(free, func(a, b PlanRow) int {
			if pins[a.Key].Pinned != pins[b.Key].Pinned {
				if pins[a.Key].Pinned {
					return -1
				}
				return 1
			}
			return strings.Compare(strings.TrimPrefix(a.Key, date+"/"+a.Account+"/"), strings.TrimPrefix(b.Key, date+"/"+b.Account+"/"))
		})
		rows = append(rows, free[:max(0, min(left, len(free)))]...)
	}
	return rows, busy, nil
}

func planText(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

func matchesRule(text string, rules []string) bool {
	for _, r := range rules {
		if strings.Contains(text, planText(r)) {
			return true
		}
	}
	return false
}

type proposal struct {
	TopicID  string `json:"topic_id,omitempty"`
	Topic    string `json:"topic,omitempty"`
	Angle    string `json:"angle,omitempty"`
	Rubric   string `json:"rubric,omitempty"`
	Series   string `json:"series,omitempty"`
	Why      string `json:"why,omitempty"`
	Format   string `json:"format,omitempty"`
	Evidence string `json:"evidence,omitempty"`
	score    int
}

func candidates(ctx context.Context, q goalReader, brand string, g ProducerGoal, busy map[string]bool) ([]proposal, int, error) {
	notes, err := topicMemories(ctx, q, brand, "")
	if err != nil {
		return nil, 0, err
	}
	rows, err := q.QueryContext(ctx, seriesTopics+`
 SELECT m.id,(SELECT count(*) FROM editorial_pool ep WHERE ep.topic_id=m.id AND ep.uses<3)>=t.min_clean_shots
 FROM members m JOIN topics t ON t.id=m.id
 WHERE t.status NOT IN ('FAILED','SCOUTING') AND t.id NOT GLOB 'top_feed_*' AND t.autopilot_enabled=0`, brand)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	ready := map[string]bool{}
	for rows.Next() {
		var id string
		var footage bool
		if err = rows.Scan(&id, &footage); err != nil {
			return nil, 0, err
		}
		ready[id] = footage
	}
	if err = rows.Err(); err != nil {
		return nil, 0, err
	}
	denied := map[string]bool{}
	group := func(n TopicMemory) string {
		if n.Series == "" {
			return "id/" + n.TopicID
		}
		return "series/" + planText(n.Series)
	}
	groups := map[string]string{}
	for _, n := range notes {
		groups[n.TopicID] = group(n)
		for _, angle := range n.Rejected {
			denied[group(n)+"\n"+planText(angle)] = true
		}
		if busy[n.TopicID] {
			busy[planText(n.Query)] = true
		}
	}
	history, err := q.QueryContext(ctx, "SELECT a.topic_id,a.angle_title FROM topic_angles a JOIN topics t ON t.id=a.topic_id WHERE t.brand_id=?", brand)
	if err != nil {
		return nil, 0, err
	}
	defer history.Close()
	for history.Next() {
		var id, angle string
		if err = history.Scan(&id, &angle); err != nil {
			return nil, 0, err
		}
		denied[groups[id]+"\n"+planText(angle)] = true
	}
	if err = history.Err(); err != nil {
		return nil, 0, err
	}
	var out []proposal
	missing := 0
	for _, n := range notes {
		ok, exists := ready[n.TopicID]
		if !exists || busy[n.TopicID] || busy[planText(n.Query)] {
			continue
		}
		p := proposal{TopicID: n.TopicID, Topic: n.Query, Series: n.Series, Rubric: n.Rubric, Angle: n.Promise, Why: "Є кадри в редакційному пулі", Format: "Коротке відео з кадрами"}
		if p.Angle == "" {
			p.Angle = "Що варто знати про «" + n.Query + "»?"
		} else {
			p.score += 2
			p.Why += " · обіцянка серії"
		}
		text := planText(strings.Join([]string{n.Query, n.Series, n.Rubric, p.Angle}, " "))
		if matchesRule(text, g.Exclude) || denied[group(n)+"\n"+planText(p.Angle)] || planText(p.Angle) == planText(n.Last) {
			continue
		}
		if !ok {
			missing++
			continue
		}
		if matchesRule(text, g.Topics) {
			p.score += 4
			p.Why += " · пріоритет власника"
		}
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b proposal) int {
		if a.score != b.score {
			return b.score - a.score
		}
		if x := strings.Compare(planText(a.Topic), planText(b.Topic)); x != 0 {
			return x
		}
		return strings.Compare(a.TopicID, b.TopicID)
	})
	return out, missing, nil
}
