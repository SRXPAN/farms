package pipeline

import (
	"slices"
	"sync"
	"time"

	"farms/internal/db"
)

// The stages of the work on a script, in the order of one video.
const (
	ScriptPrepare   = "prepare"   // the order is accepted, tools and limits are being checked
	ScriptFootage   = "footage"   // a held order looks for the shots it lacks
	ScriptFragments = "fragments" // the best parts of a donor are being chosen
	ScriptWriting   = "writing"
	ScriptReviewing = "review" // the editor reads and fixes a text written before its footage
)

var scriptStages = map[string]string{ScriptPrepare: "Підготовка", ScriptFootage: "Пошук кадрів",
	ScriptFragments: "Вибір фрагментів", ScriptWriting: "Написання сценарію", ScriptReviewing: "Редактура"}

// ScriptJob is the work on a script right now. The card, the inspector and the studio draw this and
// never guess from events.
type ScriptJob struct {
	Stage      string   `json:"stage"`
	Label      string   `json:"stage_label"`
	Title      string   `json:"title"`       // topic or donor video
	SourceType string   `json:"source_type"` // topic | donor
	TopicID    string   `json:"topic_id,omitempty"`
	SourceID   string   `json:"source_id,omitempty"`
	VariantID  string   `json:"variant_id,omitempty"`
	Brands     []string `json:"brand_ids"`
	// Progress is set only when several scripts were ordered. The time of one call is unknown.
	Progress  *int   `json:"progress_pct"`
	Done      int    `json:"done"`
	Total     int    `json:"total"`
	StartedAt string `json:"started_at"`
}

// scriptTask is one tracked job. A task without a stage is not shown.
type scriptTask struct {
	store *db.Store
	job   ScriptJob
}

var scripts struct {
	sync.Mutex
	tasks []*scriptTask
}

func beginScript(store *db.Store, job ScriptJob) *scriptTask {
	if job.StartedAt == "" {
		job.StartedAt = db.FormatTime(time.Now())
	}
	t := &scriptTask{store, job}
	scripts.Lock()
	defer scripts.Unlock()
	scripts.tasks = append(scripts.tasks, t)
	return t
}

func (t *scriptTask) set(stage string) {
	scripts.Lock()
	defer scripts.Unlock()
	t.job.Stage = stage
}

func (t *scriptTask) count(done, total int) {
	scripts.Lock()
	defer scripts.Unlock()
	t.job.Done, t.job.Total = done, total
}

func (t *scriptTask) end() {
	scripts.Lock()
	defer scripts.Unlock()
	scripts.tasks = slices.DeleteFunc(scripts.tasks, func(x *scriptTask) bool { return x == t })
}

// ActiveScript returns the script work of this process that went the furthest. A second order that only
// waits for the lock never hides the one being written.
func ActiveScript(store *db.Store) *ScriptJob {
	order := []string{"", ScriptPrepare, ScriptFootage, ScriptFragments, ScriptWriting, ScriptReviewing}
	scripts.Lock()
	defer scripts.Unlock()
	var best *ScriptJob
	for _, t := range scripts.tasks {
		if t.store != store || t.job.Stage == "" || best != nil && slices.Index(order, t.job.Stage) < slices.Index(order, best.Stage) {
			continue
		}
		job := t.job
		best = &job
	}
	if best != nil {
		best.complete()
	}
	return best
}

func (j *ScriptJob) complete() {
	j.Label = scriptStages[j.Stage]
	if j.Total > 1 {
		pct := j.Done * 100 / j.Total
		j.Progress = &pct
	}
	if j.Brands == nil {
		j.Brands = []string{}
	}
}

// ScriptJobOf describes work found in the database: another process is doing it.
func ScriptJobOf(w db.ScriptWork) *ScriptJob {
	j := ScriptJob{Stage: ScriptWriting, Title: w.Title, SourceType: "donor", SourceID: w.SourceID, VariantID: w.VariantID, StartedAt: w.LockedAt}
	if w.BrandID != "" {
		j.Brands = []string{w.BrandID}
	}
	j.complete()
	return &j
}

func topicJob(t db.Topic) ScriptJob {
	return ScriptJob{Title: t.Query, SourceType: "topic", TopicID: t.ID, Brands: []string{t.BrandID}, Total: 1}
}
