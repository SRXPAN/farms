package db

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

// producerFarm uses the real publication triggers. "shared" is on both channels.
type producerFarm struct {
	decisionFarm
	other string
	start time.Time
}

func newProducerFarm(t *testing.T) producerFarm {
	t.Helper()
	f := producerFarm{decisionFarm: newDecisionFarm(t), start: decided.Add(24 * time.Hour)}
	b, err := f.CreateBrand(t.Context(), Brand{Slug: "other", Name: "Other", Niche: "news",
		Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC"}, decided)
	if err != nil {
		t.Fatal(err)
	}
	f.other = b.ID
	for _, a := range []struct{ id, brand string }{{"one", f.brand}, {"two", f.brand}, {"outside", f.other}} {
		f.exec(`INSERT INTO platform_accounts(id,brand_id,platform,handle,execution_mode,account_status,
 max_posts_per_day,lock_daily_limit,created_at,updated_at)
 VALUES(?1,?2,'youtube','@'||?1,'manual_outbox','ACTIVE',3,3,?3,?3)`, a.id, a.brand, FormatTime(decided))
	}
	for i, v := range []struct{ id, genre string }{
		{"shared", "news"}, {"zero", "news"}, {"guide", "guide"}, {"private", "news"},
		{"late", "news"}, {"missing", "news"}, {"foreign", "news"}, {"future", "news"}, {"queued", "news"},
	} {
		brand := f.brand
		if v.id == "foreign" {
			brand = f.other
		}
		f.exec(`INSERT INTO source_clips(id,source_id,start_ms,end_ms,status,created_at,updated_at)
 VALUES('clip_'||?1,'src_t1',?2,?2+1,'READY',?3,?3)`, v.id, i+10, FormatTime(decided))
		f.exec(`INSERT INTO variants(id,clip_id,brand_id,recipe_id,language,status,script_json,duration_sec,created_at,updated_at)
 VALUES(?1,'clip_'||?1,?2,'topic_autopilot','uk-UA','READY',json_object('genre',?3,'hook_text','Why?'),20,?4,?4)`,
			v.id, brand, v.genre, FormatTime(decided))
	}
	f.exec(`INSERT INTO topic_angles(id,topic_id,angle_title,hook_summary,variant_id,used_at)
 VALUES('ap-angle','t1','Battery costs','Why?','shared',?)`, FormatTime(decided))
	for _, p := range []struct {
		id, variant, account, visibility string
		offset                           time.Duration
	}{
		{"first", "shared", "one", "public", 0}, {"repeat", "shared", "two", "public", time.Minute},
		{"zero", "zero", "one", "public", 0}, {"guide", "guide", "two", "public", 0},
		{"private", "private", "one", "private", 0}, {"late", "late", "one", "public", 0},
		{"missing", "missing", "one", "public", 0}, {"foreign", "foreign", "outside", "public", 0},
		{"future", "future", "one", "public", 240 * time.Hour},
	} {
		f.exec(`INSERT INTO publications(id,variant_id,account_id,platform,status,studio_visibility,scheduled_at,
 published_at,post_url,created_at,updated_at) VALUES(?1,?2,?3,'youtube','PUBLISHED',?4,?5,?5,'https://example.test/'||?1,?5,?5)`,
			p.id, p.variant, p.account, p.visibility, FormatTime(f.start.Add(p.offset)))
	}
	f.exec(`INSERT INTO publications(id,variant_id,account_id,platform,status,scheduled_at,created_at,updated_at)
 VALUES('queued','queued','one','youtube','SCHEDULED',?1,?1,?1)`, FormatTime(f.start))
	f.measure("first", 24, 100, "extractor", nil, nil)
	f.measure("repeat", 24, 400, "extractor", nil, nil)
	f.measure("zero", 24, 0, "owner", 0, -1)
	f.measure("guide", 24, 20, "owner", 5300, 0)
	f.measure("private", 24, 777, "owner", nil, nil)
	f.measure("foreign", 24, 999, "owner", nil, nil)
	f.measure("late", 40, 555, "owner", nil, nil)
	return f
}

func (f producerFarm) measure(id string, hours, views int, origin string, retention, subs any) {
	f.exec(`INSERT INTO publication_metrics(publication_id,collected_at,views,origin,retention_bp,subscribers_delta)
 VALUES(?,?,?,?,?,?)`, id, FormatTime(f.start.Add(time.Duration(hours)*time.Hour)), views, origin, retention, subs)
}

func (f producerFarm) report(account string, at time.Time) FormatResults {
	f.t.Helper()
	out, err := f.FormatResultsAt(f.t.Context(), f.brand, account, at)
	if err != nil {
		f.t.Fatal(err)
	}
	return out
}

func TestProducerCutoff(t *testing.T) {
	f := newProducerFarm(t)
	at := f.start.Add(24 * time.Hour)
	before := f.report("", at)
	if len(before.Ages) != 3 || len(before.Ages[0].Groups) != 2 || before.Skipped != 2 {
		t.Fatalf("want two genres, late and missing skipped: %+v", before)
	}
	g := before.Ages[0].Groups[1]
	if g.Genre != "news" || g.Videos != 2 || *g.Views != 50 || g.Measured != 1 || *g.Retention != 0 || *g.Subs != -1 {
		t.Fatalf("incorrect brand cohort: %+v", g)
	}
	if early := f.report("", at.Add(-time.Millisecond)); len(early.Ages[0].Groups) != 0 || early.Skipped != 6 {
		t.Fatalf("early report: %+v", early)
	}
	// A later owner observation replaces the extractor in cohort_samples. It must
	// neither change the earlier report nor erase the sample it replaced.
	f.measure("first", 25, 300, "owner", 7200, 4)
	f.measure("missing", 72, 800, "owner", nil, nil)
	f.measure("guide", 168, 900, "extractor", nil, nil)
	if after := f.report("", at); !reflect.DeepEqual(before, after) {
		t.Fatalf("future observations leaked: %+v", after)
	}
	later := f.report("", f.start.Add(168*time.Hour))
	if *later.Ages[0].Groups[1].Views != 150 || later.Skipped != 1 ||
		*later.Ages[1].Groups[0].Views != 800 || *later.Ages[2].Groups[0].Views != 900 {
		t.Fatalf("age mismatch: %+v", later)
	}
	current, err := f.FormatResults(t.Context(), f.brand)
	if err != nil || !reflect.DeepEqual(current, f.report("", f.start.Add(300*time.Hour))) {
		t.Fatalf("history disagrees with current report: %+v %v", current, err)
	}
}

func TestProducerChannelScope(t *testing.T) {
	f := newProducerFarm(t)
	at := f.start.Add(24 * time.Hour)
	channel := f.report("two", at)
	if len(channel.Ages[0].Groups) != 2 || channel.Skipped != 0 {
		t.Fatalf("channel lost its own copy: %+v", channel)
	}
	if g := channel.Ages[0].Groups[1]; g.Videos != 1 || *g.Views != 400 || g.Retention != nil || g.Subs != nil {
		t.Fatalf("wrong channel metrics: %+v", g)
	}
	if other := f.report("outside", at); len(other.Ages[0].Groups) != 0 || other.Skipped != 0 {
		t.Fatalf("cross-brand leak: %+v", other)
	}
	if _, err := f.FormatResultsAt(t.Context(), "", "", at); err == nil {
		t.Fatal("empty brand should not read all brands")
	}
	if _, err := f.FormatResultsAt(t.Context(), f.brand, "", time.Time{}); err == nil {
		t.Fatal("missing cutoff")
	}
}

func TestProducerReadOnly(t *testing.T) {
	f := newProducerFarm(t)
	ctx := t.Context()
	if hint, err := f.Feedback(ctx, f.brand); err != nil || hint == "" {
		t.Fatalf("fixture needs a real feedback signal: %q %v", hint, err)
	}
	if err := f.ApplyStudioPatch(ctx, f.brand, StudioPatch{Editor: json.RawMessage(`{"use_feedback":false}`)}, decided); err != nil {
		t.Fatal(err)
	}
	// Watch for writes, including delete/reinsert of a row with identical values.
	conn, err := f.reader.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	version := func() int {
		var v int
		if err := conn.QueryRowContext(ctx, "PRAGMA data_version").Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	start := version()
	for range 2 {
		f.report("one", f.start.Add(48*time.Hour))
		if hint, err := f.Feedback(ctx, f.brand); err != nil || hint != "" {
			t.Fatalf("disabled feedback: %q %v", hint, err)
		}
	}
	if version() != start {
		t.Fatal("report changed the database, including queue or manual limits")
	}
}
