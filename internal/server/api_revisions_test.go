package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/db"
	"farms/internal/pipeline"
)

type revBench struct {
	t     *testing.T
	s     *Server
	store *db.Store
	root  string
	h     http.Handler
}

func newRevBench(t *testing.T) *revBench {
	s, store, root := newTestServer(t)
	s.run.running, s.run.kind = true, "Інша задача" // the check itself has its own tests and needs ffmpeg
	return &revBench{t: t, s: s, store: store, root: root, h: s.Handler()}
}

func (b *revBench) exec(q string, args ...any) {
	b.t.Helper()
	if _, err := b.store.Writer().Exec(q, args...); err != nil {
		b.t.Fatal(err)
	}
}

func (b *revBench) brand(slug string) string {
	b.t.Helper()
	brand, err := b.store.CreateBrand(context.Background(), db.Brand{Slug: slug, Name: slug, Niche: "n", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC"}, time.Now())
	if err != nil {
		b.t.Fatal(err)
	}
	return brand.ID
}

func (b *revBench) video(brand string, n int) string {
	b.t.Helper()
	ctx, now := context.Background(), time.Now()
	src, _, err := b.store.AddOrGetSource(ctx, fmt.Sprintf("https://www.youtube.com/watch?v=mediamedia%d", n), now)
	if err != nil {
		b.t.Fatal(err)
	}
	clip, _, err := b.store.CreateOrGetClip(ctx, db.SourceClip{SourceID: src.ID, EndMs: 20000, RecipeID: "r"}, now)
	if err != nil {
		b.t.Fatal(err)
	}
	v, _, err := b.store.CreateOrGetVariant(ctx, db.Variant{ClipID: clip.ID, BrandID: brand, RecipeID: "r", Language: "en-US"}, now)
	if err != nil {
		b.t.Fatal(err)
	}
	b.exec("INSERT INTO variant_editorial(variant_id,order_key) VALUES(?,'k')", v.ID)
	return v.ID
}

func (b *revBench) work(id string) string {
	v, err := b.store.GetVariantView(context.Background(), id)
	if err != nil {
		b.t.Fatal(err)
	}
	return b.s.workdir(v)
}

// render writes a finished version where the renderer leaves it. Every file carries the word of the version.
func (b *revBench) render(id, word string) {
	b.t.Helper()
	dir := b.work(id)
	_ = os.MkdirAll(dir, 0o755)
	put := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			b.t.Fatal(err)
		}
		return p
	}
	video, cover := put("video.mp4", "film "+word), put("cover.jpg", "cover "+word)
	put("subs.ass", "Dialogue: 0,0:00:00.50,0:00:01.50,Default,,0,0,0,,"+word)
	audio, words := put("narration.wav", "voice "+word), put("words.json", `["`+word+`"]`)
	aSum, _ := fileSum(audio)
	wSum, _ := fileSum(words)
	raw, _ := json.Marshal(map[string]any{"key": word, "audio_sha256": aSum, "words_sha256": wSum, "data": map[string]any{"audio_path": audio, "words_path": words}})
	put("voice_checkpoint.json", string(raw))
	b.exec(`UPDATE variants SET status='READY',qc_status='PASSED',qc_report='{"word":"`+word+`"}',video_path=?,cover_path=?,script_json=?,render_manifest=?,voice_id=?,duration_sec=?,
 updated_at=? WHERE id=?`, video, cover, `{"word":"`+word+`"}`, `{"word":"`+word+`"}`, "voice-"+word, float64(len(word)), db.FormatTime(time.Now()), id)
	b.exec("UPDATE variant_editorial SET approved=1,review=? WHERE variant_id=?", `{"word":"`+word+`"}`, id)
	b.exec(`INSERT INTO video_decisions(variant_id,video_sha256,script_sha256,rules,state,score,checked,approval,created_at) VALUES(?,?,?,'r','ready',90,100,'manual','t')`,
		id, db.FileSHA256(video), db.TextHash(`{"word":"`+word+`"}`))
}

// holds checks that every part of a video belongs to the same version.
func (b *revBench) holds(id, word, status string) {
	b.t.Helper()
	row, err := b.store.RevisionRow(context.Background(), id)
	if err != nil {
		b.t.Fatal(err)
	}
	if row.Script != `{"word":"`+word+`"}` || row.Manifest != row.Script || row.Voice != "voice-"+word || *row.Seconds != float64(len(word)) ||
		row.Editorial.Review != row.Script || row.Status != status {
		b.t.Fatalf("база тримає іншу версію, треба %s: %+v", word, row)
	}
	dir := filepath.Dir(row.Video)
	for path, want := range map[string]string{row.Video: "film " + word, row.Cover: "cover " + word, filepath.Join(dir, "narration.wav"): "voice " + word,
		filepath.Join(b.work(id), "narration.wav"): "voice " + word, filepath.Join(b.work(id), "words.json"): `["` + word + `"]`} {
		if got, err := os.ReadFile(path); err != nil || string(got) != want {
			b.t.Fatalf("%s: %q, треба %q (%v)", path, got, want, err)
		}
	}
	if subs, _ := os.ReadFile(filepath.Join(dir, "subs.ass")); !strings.HasSuffix(string(subs), word) {
		b.t.Fatalf("титри іншої версії: %s", subs)
	}
	if len(pipeline.KeptVoice(b.work(id))) != 3 {
		b.t.Fatal("озвучка більше не придатна для наступного монтажу")
	}
	left, _ := filepath.Glob(filepath.Join(b.work(id), "*.*"))
	for _, p := range left {
		if strings.HasSuffix(p, ".new") || strings.HasSuffix(p, ".old") {
			b.t.Fatal("лишився тимчасовий файл", p)
		}
	}
}

func (b *revBench) list(id string) (out struct {
	Revisions   []revisionCard `json:"revisions"`
	Seen        string         `json:"seen"`
	Replaceable bool           `json:"replaceable"`
}) {
	b.t.Helper()
	rec := do(b.t, b.h, "GET", "/api/variants/"+id+"/revisions", nil, nil)
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		b.t.Fatal(rec.Code, rec.Body)
	}
	return out
}

func (b *revBench) keep(id string) string {
	b.t.Helper()
	rec := do(b.t, b.h, "POST", "/api/variants/"+id+"/revisions/snapshot", map[string]string{}, nil)
	var out revisionCard
	if rec.Code != 201 || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		b.t.Fatal(rec.Code, rec.Body)
	}
	return out.ID
}

func (b *revBench) restore(id, rev, seen string, want int) string {
	b.t.Helper()
	rec := do(b.t, b.h, "POST", "/api/variants/"+id+"/revisions/"+rev+"/restore", map[string]string{"seen": seen}, nil)
	if rec.Code != want {
		b.t.Fatalf("повернення: %d, треба %d: %s", rec.Code, want, rec.Body)
	}
	if want != 200 && strings.Contains(rec.Body.String(), `"ok":true`) {
		b.t.Fatal("помилка показана як успіх", rec.Body)
	}
	return rec.Body.String()
}

// A version comes back with all its parts, waits for a new check, and the version before it can come back as well.
// The other video of the brand and the video of another brand stay as they are.
func TestRevisionComesBackWhole(t *testing.T) {
	b := newRevBench(t)
	one, two := b.brand("one"), b.brand("two")
	id, same, other := b.video(one, 1), b.video(one, 2), b.video(two, 3)
	b.render(same, "same")
	b.render(other, "other")
	b.render(id, "first")
	first := b.keep(id)
	if again := b.keep(id); again != first {
		t.Fatal("та сама версія збережена двічі")
	}
	b.render(id, "second!")

	got := b.restore(id, first, b.list(id).Seen, 200)
	if !strings.Contains(got, `"check":"waiting"`) || !strings.Contains(got, "перевірка не почалася") {
		t.Fatal("не сказано, що перевірка чекає", got)
	}
	b.holds(id, "first", "REVIEW_BUFFER")
	var qc, approval string
	if err := b.store.Writer().QueryRow(`SELECT qc_status,(SELECT approval FROM video_decisions WHERE variant_id=v.id ORDER BY id DESC LIMIT 1) FROM variants v WHERE id=?`, id).Scan(&qc, &approval); err != nil {
		t.Fatal(err)
	}
	if qc != "PENDING" || approval != "" {
		t.Fatal("стара перевірка діє для іншого файлу", qc, approval)
	}
	if err := b.store.ApproveReviewed(context.Background(), id, time.Now(), true, 0); err == nil {
		t.Fatal("версію схвалено без нової перевірки")
	}
	l := b.list(id)
	if len(l.Revisions) != 2 || !l.Revisions[0].Whole {
		t.Fatalf("%+v", l.Revisions)
	}
	b.restore(id, l.Revisions[0].ID, l.Seen, 200)
	b.holds(id, "second!", "REVIEW_BUFFER")
	if dirs, _ := filepath.Glob(filepath.Join(b.work(id), "rev_*")); len(dirs) != 1 {
		t.Fatal("розпаковані версії накопичуються", dirs)
	}
	b.holds(same, "same", "READY")
	b.holds(other, "other", "READY")
	b.restore(other, first, b.list(other).Seen, 404)
}

// Whatever goes wrong, the present version stays whole and nothing says that the other one is back.
func TestRevisionErrorLeavesThePresentVersion(t *testing.T) {
	for name, spoil := range map[string]func(b *revBench, id, rev string) (seen string){
		"змінений файл": func(b *revBench, id, rev string) string {
			_ = os.WriteFile(filepath.Join(b.s.variantRevDir(id), rev, "video.mp4"), []byte("film FIRST"), 0o600)
			return b.list(id).Seen
		},
		"зниклий файл": func(b *revBench, id, rev string) string {
			_ = os.Remove(filepath.Join(b.s.variantRevDir(id), rev, "subs.ass"))
			return b.list(id).Seen
		},
		"старий формат": func(b *revBench, id, rev string) string {
			_ = os.WriteFile(filepath.Join(b.s.variantRevDir(id), rev, "meta.json"), []byte(`{"id":"`+rev+`","variant_id":"`+id+`","has_video":true}`), 0o600)
			return b.list(id).Seen
		},
		"пошкоджений опис": func(b *revBench, id, rev string) string {
			_ = os.WriteFile(filepath.Join(b.s.variantRevDir(id), rev, "meta.json"), []byte(`{"id"`), 0o600)
			return b.list(id).Seen
		},
		"чужий файл в описі": func(b *revBench, id, rev string) string {
			p := filepath.Join(b.s.variantRevDir(id), rev, "meta.json")
			raw, _ := os.ReadFile(p)
			_ = os.WriteFile(p, []byte(strings.Replace(string(raw), `"name":"cover.jpg"`, `"name":"../../../factory.db"`, 1)), 0o600)
			return b.list(id).Seen
		},
		"ролик змінився після відкриття": func(b *revBench, id, rev string) string {
			seen := b.list(id).Seen
			b.exec("UPDATE variants SET updated_at='2099-01-01T00:00:00Z' WHERE id=?", id)
			return seen
		},
		"сторінка без версії": func(b *revBench, id, rev string) string { return "" },
		"озвучку не можна замінити": func(b *revBench, id, rev string) string {
			// A folder in the place of the backup name stops the swap after the base has been updated.
			_ = os.MkdirAll(filepath.Join(b.work(id), "words.json.old", "busy"), 0o755)
			b.t.Cleanup(func() { _ = os.RemoveAll(filepath.Join(b.work(id), "words.json.old")) })
			return b.list(id).Seen
		},
		"база відмовила": func(b *revBench, id, rev string) string {
			b.exec("CREATE TRIGGER no BEFORE UPDATE ON video_decisions BEGIN SELECT RAISE(ABORT,'no'); END")
			return b.list(id).Seen
		},
	} {
		t.Run(name, func(t *testing.T) {
			b := newRevBench(t)
			id := b.video(b.brand("one"), 1)
			b.render(id, "first")
			rev := b.keep(id)
			b.render(id, "second!")
			b.restore(id, rev, spoil(b, id, rev), 409)
			_ = os.RemoveAll(filepath.Join(b.work(id), "words.json.old"))
			b.holds(id, "second!", "READY")
			if dirs, _ := filepath.Glob(filepath.Join(b.work(id), "rev_*")); len(dirs) != 0 {
				t.Fatal("лишилися файли невдалої спроби", dirs)
			}
		})
	}
}

// A planned, exported or published video keeps the version its delivery was promised with.
func TestRevisionNeverChangesAPlannedVideo(t *testing.T) {
	b := newRevBench(t)
	brand := b.brand("one")
	id := b.video(brand, 1)
	b.render(id, "first")
	rev := b.keep(id)
	b.render(id, "second!")
	acc, err := b.store.CreateAccount(context.Background(), db.PlatformAccount{BrandID: brand, Platform: "youtube", Handle: "@one"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	b.exec(`INSERT INTO publications(id,variant_id,account_id,platform,scheduled_at,status,created_at,updated_at) VALUES('pub_1',?,?,'youtube','2030-01-01T00:00:00Z','SCHEDULED','t','t')`, id, acc.ID)
	for _, status := range []string{"SCHEDULED", "PUBLISHING", "EXPORTED", "PUBLISHED", "ACTION_REQUIRED"} {
		b.exec("UPDATE publications SET status=?", status)
		l := b.list(id)
		if l.Replaceable {
			t.Fatal("кнопка доступна для", status)
		}
		b.restore(id, rev, l.Seen, 409)
		b.holds(id, "second!", "READY")
	}
	b.exec("UPDATE publications SET status='SUPERSEDED'")
	b.restore(id, rev, b.list(id).Seen, 200)
	b.holds(id, "first", "REVIEW_BUFFER")
	for _, status := range []string{"RENDERING", "VALIDATING", "MUTATING"} {
		b.exec("UPDATE variants SET status=?", status)
		b.restore(id, rev, b.list(id).Seen, 409)
	}
}

// An author who has begun to change the text may still return to the film, and the text of the draft is not lost.
func TestRevisionReplacesADraft(t *testing.T) {
	b := newRevBench(t)
	id := b.video(b.brand("one"), 1)
	b.render(id, "first")
	rev := b.keep(id)
	b.exec(`UPDATE variants SET status='MUTATED',storyboard_hold=1,video_path=NULL,cover_path=NULL,script_json='{"word":"draft"}',updated_at='2030-01-01T00:00:00Z' WHERE id=?`, id)
	b.restore(id, rev, b.list(id).Seen, 200)
	b.holds(id, "first", "REVIEW_BUFFER")
	l := b.list(id)
	if len(l.Revisions) != 2 || !l.Revisions[0].Draft || !l.Revisions[0].Whole {
		t.Fatalf("%+v", l.Revisions)
	}
	if got := b.restore(id, l.Revisions[0].ID, l.Seen, 200); strings.Contains(got, `"check"`) {
		t.Fatal("чернетку відправлено на перевірку файлу", got)
	}
	row, err := b.store.RevisionRow(context.Background(), id)
	if err != nil || !row.Draft() || row.Video != "" || row.Script != `{"word":"draft"}` {
		t.Fatal(err, row)
	}
}
