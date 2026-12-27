package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"farms/internal/db"
	"farms/internal/editorial"
	"farms/internal/monetize"
	"farms/internal/research"
)

// The story of Lantern: the bus, the bridge and the corrected hour. The writer tries to invent a price and
// to fill a scene with water; both leave the text before anybody hears it.
func TestUkrainianStoryFromTopicToAnswer(t *testing.T) {
	ctx := context.Background()
	m := newWriterMock()
	m.idea = func(int) string {
		raw, _ := json.Marshal(part{"concepts": []part{
			{"genre": "news", "title": "Ціна ремонту", "hook": "Скільки коштує міст?", "promise": "Яка ціна ремонту?", "answer": "Ремонт коштує 5 мільйонів", "facts": []string{"F1"}, "benefit": "знати ціну ремонту", "fit": 3},
			{"genre": "news", "title": "Сімка без мосту", "hook": "Проїдеш через міст?", "promise": "Коли автобус №7 не їде через міст?", "answer": "Маршрут змінено з 09:00 до 12:00", "facts": []string{"F1"}, "benefit": "вчасно знайти автобус", "fit": 2}}})
		return string(raw)
	}
	const water = "Але це ще не все, дивись до кінця, бо далі буде справді цікаво кожному пасажиру."
	const useful = "Якщо твоя зупинка біля мосту, вийди раніше й подивись схему руху на сусідній вулиці."
	m.script = func(int) string {
		raw, _ := json.Marshal(part{"hook_text": "Проїдеш через міст автобусом №7?", "caption_text": "Автобус №7 у місті Ліхтар тимчасово оминає міст. Перевір час перед виходом.", "hashtags": []string{"#ліхтар"}, "scenes": []part{
			scene("event", "question", "Збираєшся їхати автобусом №7 через міст у Ліхтарі? Спершу глянь на годинник."),
			scene("source", "fact", "Про зміну написали на міському сайті Ліхтаря, тож це не чутка від сусіда.", "F1"),
			scene("context", "fact", "На мосту ремонт, і саме через ремонт мосту автобус тимчасово змінює свій маршрут.", "F1"),
			scene("effects", "opinion", water),
			scene("unknown", "opinion", "Вартості робіт у повідомленні немає, тому вигадувати її ми не будемо й чекаємо пояснень."),
			scene("answer", "fact", "Отже, запам’ятай: автобус №7 не їде через міст, маршрут змінено з 09:00 до 12:00.", "F1")}})
		return string(raw)
	}
	m.mend = func(int) string {
		raw, _ := json.Marshal(part{"parts": []part{{"id": "s4", "text": useful, "facts": []string{}, "stance": "opinion"}}})
		return string(raw)
	}
	t.Setenv("RESEARCH_PRIMARY", "city.example.org")
	f := newMoneyFarm(t, m.reply)
	ts := db.FormatTime(regressNow)
	if _, err := f.Store.CreateBrand(ctx, db.Brand{ID: "brand_uk", Slug: "uk", Name: "UA", Niche: "місто", Language: "uk-UA", MarketCountry: "UA", TargetTimezone: "Europe/Kyiv", AutoApprove: true}, regressNow); err != nil {
		t.Fatal(err)
	}
	topic, err := f.Store.CreateTopic(ctx, "brand_uk", "Автобус №7 Ліхтар", nil, regressNow)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`INSERT INTO brand_feeds(id,brand_id,provider,target,created_at,updated_at) VALUES('feed','brand_uk','hackernews','ai',?1,?1)`,
		`INSERT INTO feed_items(id,feed_id,brand_id,external_id,title,title_fp,url,created_at) VALUES('i','feed','brand_uk','1','Автобус №7 Ліхтар','fp','https://city.example.org/n',?1)`} {
		if _, err := f.Store.Writer().Exec(q, ts); err != nil {
			t.Fatal(err)
		}
	}
	f.setArticle(t, "Автобус №7 у місті Ліхтар змінить маршрут з 09:00 до 12:00 через ремонт мосту. Автобус №7 у Ліхтарі після ремонту мосту повернеться на звичний маршрут.", regressNow)
	svc := researchService(f.Config, f.Store, nil)
	svc.Now = f.now
	if r, _, err := ResearchTopic(ctx, svc, topic, "", &research.Settings{Kind: "news"}, 0, false); err != nil || !r.Ready {
		t.Fatalf("%+v %v", r, err)
	}
	f.topic = topic
	gen, sum, err := f.makeOrder(ctx, "boot", topic.ID, StoryOrder{Genre: editorial.Auto, Preset: monetize.Short40, Hold: true})
	if err != nil || len(gen.Created) != 1 {
		t.Fatal(sum, err)
	}
	v, text := f.text(t, gen.Created[0])
	said := spokenOf(t, v)
	if v.BrandID != "brand_uk" || text.Answer != "Маршрут змінено з 09:00 до 12:00" || strings.Contains(said, "мільйон") || strings.Contains(said, "08:00") || !strings.Contains(said, "з 09:00 до 12:00") || len(text.Review.Problems) != 0 {
		t.Fatalf("%s %+v", said, text.Review)
	}
	if len(text.Review.Fixes) != 1 || text.Review.Fixes[0].Before != water || text.Review.Fixes[0].After != useful {
		t.Fatalf("%+v", text.Review.Fixes)
	}
	t.Logf("тема: %s | хук: %s | %s | відповідь: %s", topic.Query, strings.Split(said, "|")[6], strings.Join(strings.Split(said, "|")[:3], " / "), strings.Split(said, "|")[5])
	t.Logf("вода: %q -> %q (%s)", water, useful, text.Review.Fixes[0].Why)
	// Another brand sees nothing of it.
	if angles, err := f.Store.ListTopicAngles(ctx, topic.ID); err != nil || len(angles) != 1 {
		t.Fatal(angles, err)
	}
	drafts, err := f.Store.ScriptDrafts(ctx)
	if err != nil || len(drafts) != 1 || drafts[0].BrandID != "brand_uk" {
		t.Fatal(drafts, err)
	}
}

// A cancelled order leaves neither a half-written draft nor a spent angle.
func TestCancelledOrderLeavesNothing(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	m := newWriterMock()
	m.critic = func(int) string { cancel(); return remarks() }
	f := textFarm(t, m)
	gen, _, err := f.makeOrder(ctx, "boot", f.topic.ID, StoryOrder{Genre: "news", Preset: monetize.Short40})
	if !errors.Is(err, context.Canceled) || len(gen.Created) != 0 {
		t.Fatal(gen, err)
	}
	if angles, err := f.Store.ListTopicAngles(context.Background(), f.topic.ID); err != nil || len(angles) != 0 {
		t.Fatal(angles, err)
	}
	// The answers already paid for come from the cache.
	m.critic = func(int) string { return remarks() }
	if _, _, err := f.makeOrder(context.Background(), "boot", f.topic.ID, StoryOrder{Genre: "news", Preset: monetize.Short40, Hold: true}); err != nil || m.calls["ideas"] != 1 || m.calls["script"] != 1 {
		t.Fatal(m.calls, err)
	}
}

// The scheduled video of a topic with a genre: the text first, then its footage, never published by itself.
func TestScheduledStory(t *testing.T) {
	ctx := context.Background()
	m := newWriterMock()
	f := textFarm(t, m)
	if err := f.Store.SetTopicGenre(ctx, f.topic.ID, "news"); err != nil {
		t.Fatal(err)
	}
	if err := f.Store.SetTopicPolicy(ctx, f.topic.ID, monetize.Policy{Preset: monetize.Short40}); err != nil {
		t.Fatal(err)
	}
	topic, err := f.Store.GetTopic(ctx, f.topic.ID)
	if err != nil || topic.Genre != "news" {
		t.Fatal(topic, err)
	}
	t.Setenv("PIPE_SCOUT_EMPTY", "1")
	auto := db.AutoTopic{ID: topic.ID, Min: 6, Preset: monetize.Short40}
	if ran, err := f.autoStory(ctx, "boot", topic, auto); ran || err == nil {
		t.Fatal("a video without footage", ran, err)
	}
	t.Setenv("PIPE_SCOUT_EMPTY", "")
	ran, err := f.autoStory(ctx, "boot", topic, auto)
	if err != nil || !ran || m.calls["script"] != 1 {
		t.Fatal(ran, m.calls, err)
	}
	drafts, err := f.Store.LastScripts(ctx)
	if err != nil || len(drafts) != 1 {
		t.Fatal(drafts, err)
	}
	if v, text := f.text(t, drafts[0].VariantID); v.Status != "REVIEW_BUFFER" || v.PubID != "" || !text.Approved {
		t.Fatal(v.Status, v.PubID)
	}
}

// An edit of an old draft with evidence may not bring a number nobody confirmed.
func TestOldDraftRefusesNewNumbers(t *testing.T) {
	ctx := context.Background()
	f := evidenceFarm(t, "news", cityFacts, angles)
	gen, err := f.orderStories(ctx, f.topic.ID, 1, StoryOrder{Hold: true, Preset: monetize.Short40})
	if err != nil {
		t.Fatal(err)
	}
	editor, err := OpenStory(ctx, f.Store, gen.Created[0])
	if err != nil {
		t.Fatal(err)
	}
	edit := editor.Edit
	edit.Caption = "The tour in Lantern opens on the bridge at 09:00."
	if _, err := editor.Prepare(f.Root, edit); err != nil {
		t.Fatal("a proven number was refused", err)
	}
	edit.Caption = "The tour in Lantern costs 45 dollars."
	if _, err := editor.Prepare(f.Root, edit); err == nil || !strings.Contains(err.Error(), "45") {
		t.Fatal(err)
	}
}
