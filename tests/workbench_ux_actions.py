"""Standard 01: every action changes exactly the video it names, and «done» is told only after the core has confirmed it.

    adapters/publisher/camoufox_browser/.venv/Scripts/python.exe -X utf8 tests/workbench_ux_actions.py [name of a check ...]

A temporary farm with two brands and two approved videos in each, the installed Edge, no key and no outside request. A check
looks at the page, the answer of the core and the row in the base. FACTORY_TEST_EXE picks another build. Exit code 1: failures.
"""

import json
import shutil
import sys
import tempfile
import traceback
from datetime import UTC, datetime, timedelta
from pathlib import Path

from playwright.sync_api import expect, sync_playwright
from workbench_farm import (
    BASE,
    HEADERS,
    database,
    ffmpeg,
    insert,
    poster,
    running,
    stamp,
)

PHRASES = ("Почніть ранок зі склянки води", "Відкладіть телефон на годину")
CHECKS = []


def check(fn):
    CHECKS.append(fn)
    return fn


class Farm:
    def __init__(self, page, root: Path, url: str):
        self.page, self.root, self.url = page, root, url

    def one(self, sql: str, *args):
        with database(self.root) as db:
            row = db.execute(sql, args).fetchone()
        return row[0] if row and len(row) == 1 else row

    def posts(self, video: str = "") -> int:
        return self.one("SELECT count(*) FROM publications WHERE (?1='' OR variant_id=?1) AND status!='SUPERSEDED'", video)

    def open(self, route: str = "videos", mode: str = "pro") -> None:
        self.page.goto("about:blank")
        self.page.goto(self.url + "#" + route)
        self.page.evaluate("m => FW.uxMode.set(m)", mode)
        self.page.locator(f"#view-{route.split('/')[0]}:not([aria-busy]):visible").wait_for()

    def dialog(self, name: str):
        return self.page.get_by_role("dialog", name=name, exact=True)

    def review(self, video: str):
        """The review as its own button opens it."""
        self.open()
        self.page.evaluate("id => FW.studio(id)", video)
        self.page.get_by_role("button", name="Текст і хвиля").click()
        d = self.dialog("Перегляд відео")
        d.locator(".vr-cue").first.wait_for()
        return d

    def edit(self, review, text: str) -> None:
        review.get_by_role("button", name="Редагувати фразу 0:00").click()
        self.dialog("Виправити субтитри").locator("textarea").fill(text)

    def saved_cues(self, video: str) -> str:
        raw = self.one("SELECT cues_json FROM variant_review_notes WHERE variant_id=? ORDER BY updated_at DESC", video)
        return " | ".join(cue["text"] for cue in json.loads(raw)) if raw else ""

    def toasts(self) -> str:
        return " | ".join(self.page.locator(".toast").all_inner_texts())

    def broken(self, pattern: str, status: int = 500, method: str = "") -> None:
        self.page.route(pattern, lambda r: r.fulfill(status=status, json={"error": "диск не відповів"}) if not method or r.request.method == method else r.continue_())


def seed(root: Path, client, url: str) -> None:
    post, now = poster(client, url), datetime.now(UTC)
    ts = stamp(now)
    both = {"created_at": ts, "updated_at": ts}
    film = root / "data/film.mp4"
    # The first half is silent, the second one is not: a drawn imitation cannot guess it.
    ffmpeg("-f", "lavfi", "-i", "color=c=0x1e3a5f:s=540x960:r=30:d=4", "-f", "lavfi", "-i", "sine=frequency=330:duration=4", "-af", "volume=enable='lt(t,2)':volume=0",
           "-pix_fmt", "yuv420p", film)
    ffmpeg("-i", film, "-an", "-c:v", "copy", root / "data/mute.mp4")
    for key, name, zone in (("a", "Моя кухня", "Europe/Kyiv"), ("b", "Night Walks", "America/New_York")):
        brand = post("brands", name=name, slug="brand-" + key, market_country="US", niche="Побут", language="uk-UA")
        account = post("accounts", brand_id=brand, platform="youtube", handle="@" + key)
        topic = post("topics", brand_id=brand, query="Тема " + key)
        with database(root) as db:
            db.execute("UPDATE brands SET target_timezone=? WHERE id=?", (zone, brand))
            db.execute("UPDATE platform_accounts SET account_status='ACTIVE',warmup_started_at=NULL,max_posts_per_day=3,posting_window_start='08:00',posting_window_end='22:00' WHERE id=?", (account,))
            insert(db, "sources", id="src_" + topic, url="topic://" + topic, origin_platform="topic", external_id=topic, status="CLIPPED", **both)
            for i in (1, 2):
                video, folder = f"var_{key}{i}", root / f"temp/film_{key}{i}"
                folder.mkdir(parents=True)
                shutil.copyfile(root / ("data/mute.mp4" if video == "var_b2" else "data/film.mp4"), folder / "video.mp4")
                (folder / "subs.ass").write_text("[Events]\n" + "".join(f"Dialogue: 0,0:00:0{n * 2}.00,0:00:0{n * 2 + 2}.00,Default,,0,0,0,,{text}\n" for n, text in enumerate(PHRASES)), encoding="utf8")
                insert(db, "source_clips", id=video, source_id="src_" + topic, start_ms=i, end_ms=i + 1, status="READY", **both)
                script = {"topic_id": topic, "shot_ids": [], "hook_text": f"Відео {key}{i}", "caption_text": "Підпис", "scenes": []}
                insert(db, "variants", id=video, clip_id=video, brand_id=brand, recipe_id="topic_autopilot", language="uk-UA", status="READY", qc_status="PASSED",
                       storyboard_hold=0, script_json=json.dumps(script), video_path=str(folder / "video.mp4"), duration_sec=4, **both)


@check
def one_video_is_planned_alone(f: Farm) -> None:
    f.open()
    before = f.posts()
    card = f.page.locator(".video-tile", has=f.page.locator("[data-video=var_a1]"))
    card.hover()
    card.get_by_role("button", name="Запланувати").click()
    d = f.dialog("Запланувати це відео")
    expect(d.locator("[data-video]")).to_have_count(1)
    expect(d).to_contain_text("Europe/Kyiv")
    assert f.posts() == before, "a look at the form has planned something"
    wall = (datetime.now(UTC) + timedelta(days=2)).strftime("%Y-%m-%dT11:30")
    d.locator("[name=when]").fill(wall)
    f.broken("**/api/schedule")
    d.get_by_role("button", name="Запланувати").click()
    expect(d).to_contain_text("Нічого не заплановано")
    expect(d.locator("[name=when]")).to_have_value(wall)
    f.page.unroute("**/api/schedule")
    d.get_by_role("button", name="Запланувати").dblclick()
    expect(d).to_have_count(0)
    assert [f.posts(v) for v in ("var_a1", "var_a2", "var_b1", "var_b2")] == [1, 0, 0, 0], "a neighbour is planned"
    at = f.one("SELECT scheduled_at FROM publications WHERE variant_id='var_a1'")
    assert abs(datetime.fromisoformat(at).hour - 11) in (2, 3), at  # Kyiv, not the zone of this PC


@check
def empty_choice_plans_nothing(f: Farm) -> None:
    f.open()
    before = f.posts()
    f.page.get_by_role("button", name="Запланувати обрані").click()
    d = f.dialog("Запланувати обрані відео")
    expect(d).to_contain_text("Не вибрано жодного відео")
    expect(d.get_by_role("button", name="Запланувати")).to_be_disabled()
    reply = f.page.request.post(f.url + "api/schedule", data={"items": []}, headers=HEADERS)
    assert reply.status == 400 and f.posts() == before, reply.text()


@check
def a_phrase_is_saved_only_when_the_core_says_so(f: Farm) -> None:
    d = f.review("var_a1")
    f.broken("**/notes", method="PUT")
    f.edit(d, "Почніть ранок зі склянки соку")
    f.dialog("Виправити субтитри").get_by_role("button", name="Застосувати").click()
    expect(d.locator(".vr-saved")).to_contain_text("Не збережено")
    assert "Фразу збережено" not in f.toasts() and "Фразу оновлено" not in f.toasts() and not f.saved_cues("var_a1"), f.toasts()
    f.page.unroute("**/notes")
    d = f.review("var_a1")  # closed and opened again: the words are here and go to the core
    expect(d.locator(".vr-cue").first).to_contain_text("склянки соку")
    expect(d.locator(".vr-saved")).to_have_text("Збережено")
    assert "склянки соку" in f.saved_cues("var_a1")
    assert not any(f.saved_cues(v) for v in ("var_a2", "var_b1")), "a neighbour got the notes"


@check
def words_survive_when_the_notes_cannot_be_read(f: Farm) -> None:
    f.broken("**/notes")
    d = f.review("var_b1")
    expect(d.locator(".vr-saved")).to_contain_text("не прочиталися")
    f.edit(d, "Слова без відповіді")
    f.dialog("Виправити субтитри").get_by_role("button", name="Застосувати").click()
    expect(d.locator(".vr-saved")).to_contain_text("Не збережено")
    f.page.unroute("**/notes")
    d = f.review("var_b1")
    expect(d.locator(".vr-cue").first).to_contain_text("Слова без відповіді")
    expect(d.locator(".vr-saved")).to_have_text("Збережено")
    assert "Слова без відповіді" in f.saved_cues("var_b1")


@check
def another_window_is_a_conflict(f: Farm) -> None:
    d = f.review("var_a2")
    path = f.url + "api/variants/var_a2/notes"
    seen = f.page.request.get(path, headers=HEADERS).json()
    other = {"revision": seen["revision"], "base": seen["updated_at"], "cues": [{"start": 0, "end": 2, "text": "Чужий текст"}, {"start": 2, "end": 4, "text": PHRASES[1]}], "bookmarks": [], "checks": []}
    assert f.page.request.put(path, data=other, headers=HEADERS).ok
    d.get_by_role("button", name="Позначити 0:02").click()
    expect(d.locator(".vr-saved")).to_contain_text("іншому вікні")
    assert "Чужий текст" in f.saved_cues("var_a2"), "the other window is written over"
    d.locator(".vr-saved").get_by_role("button", name="Показати збережене").click()
    expect(d.locator(".vr-cue").first).to_contain_text("Чужий текст")


@check
def escape_does_not_lose_a_phrase(f: Farm) -> None:
    d = f.review("var_b1")
    f.edit(d, "Недописана думка")
    for _ in range(2):  # the second one closes the question, not the text
        f.page.keyboard.press("Escape")
        f.page.wait_for_timeout(150)
    expect(f.dialog("Виправити субтитри").locator("textarea")).to_have_value("Недописана думка")
    f.page.keyboard.press("Escape")
    f.dialog("Закрити без збереження?").get_by_role("button", name="Закрити", exact=True).last.click()
    expect(f.dialog("Виправити субтитри")).to_have_count(0)


@check
def the_wave_is_the_sound_of_the_file(f: Farm) -> None:
    d = f.review("var_b1")
    strip = d.locator(".vr-wave")
    expect(strip).to_have_attribute("data-wave", "ready")
    heights = strip.locator("path").first.evaluate("""p => {
      const y = [[], []];
      for (const m of p.getAttribute('d').matchAll(/M\\s*([\\d.]+)[ ,]([\\d.]+)/g)) y[+m[1] < 470 ? 0 : 1].push(Math.abs(48 - m[2]));
      return y.map(list => Math.max(...list)); }""")
    assert heights[0] < 5 < heights[1], heights
    d = f.review("var_b2")
    expect(d.locator(".vr-wave")).to_have_attribute("data-wave", "none")
    expect(d.locator(".vr-wave path")).to_have_count(0)
    expect(d).to_contain_text("показуємо лише час")


@check
def a_move_is_confirmed_and_a_refusal_changes_nothing(f: Farm) -> None:
    now = datetime.now(UTC)
    with database(f.root) as db:
        db.execute("DELETE FROM publications")
        for i, video in ((3, "var_a1"), (4, "var_a2")):
            account = db.execute("SELECT id FROM platform_accounts WHERE handle='@a'").fetchone()[0]
            insert(db, "publications", id=f"pub_{video}", variant_id=video, account_id=account, platform="youtube", status="SCHEDULED",
                   scheduled_at=stamp((now + timedelta(days=i)).replace(hour=9, minute=0, second=0, microsecond=0)), created_at=stamp(now), updated_at=stamp(now))
    at = lambda video: f.one("SELECT scheduled_at FROM publications WHERE variant_id=?", video)
    f.open("videos/calendar")
    was, days = at("var_a1"), f.page.locator(".week-day")
    card = f.page.locator("[data-pub=pub_var_a1]")
    card.drag_to(days.nth(5))
    question = f.dialog("Перенести публікацію?")
    expect(question).to_contain_text("Europe/Kyiv")
    question.get_by_role("button", name="Скасувати").click()
    expect(days.nth(3).locator("[data-pub=pub_var_a1]")).to_be_visible()
    assert at("var_a1") == was, "a drop moves the post before the answer"
    card.drag_to(days.nth(4))  # the same hour is taken by the neighbour
    question.get_by_role("button", name="Перенести").click()
    expect(f.page.locator(".toast").last).to_contain_text("Час не змінено")
    expect(days.nth(3).locator("[data-pub=pub_var_a1]")).to_be_visible()
    assert at("var_a1") == was
    neighbour = at("var_a2")
    card.drag_to(days.nth(5))
    question.get_by_role("button", name="Перенести").click()
    expect(days.nth(5).locator("[data-pub=pub_var_a1]")).to_be_visible()
    assert at("var_a1") != was and at("var_a2") == neighbour


@check
def a_post_leaves_the_plan_and_the_video_is_free(f: Farm) -> None:
    """A post of tonight in New York, looked at from a PC where it is tomorrow already."""
    now = datetime.now(UTC).replace(hour=20, minute=0)
    account = f.one("SELECT id FROM platform_accounts WHERE handle='@b'")
    with database(f.root) as db:
        insert(db, "publications", id="pub_tonight", variant_id="var_b2", account_id=account, platform="youtube", status="SCHEDULED",
               scheduled_at=stamp(now + timedelta(hours=2)), created_at=stamp(now), updated_at=stamp(now))
    far = f.page.context.browser.new_context(viewport={"width": 1440, "height": 900}, timezone_id="Pacific/Auckland").new_page()
    far.clock.set_fixed_time(now)
    far.goto(f.url + "#videos/calendar")
    expect(far.locator("[data-pub=pub_tonight]")).to_have_count(1)
    far.get_by_role("button", name="Наступний тиждень").click()  # the pages follow each other without a lost day
    expect(far.locator(".week-day b").first).to_have_text(str((now + timedelta(days=6, hours=13)).day))
    far.context.close()
    f.open("videos/calendar")
    f.page.locator("[data-pub=pub_tonight]").click()
    drawer = f.dialog("@b")
    f.broken("**/publications/pub_tonight/cancel")
    drawer.get_by_role("button", name="Зняти з розкладу").click()
    f.dialog("Зняти публікацію з розкладу?").get_by_role("button", name="Зняти з розкладу").click()
    expect(f.page.locator(".toast.bad").last).to_contain_text("лишилася в розкладі")
    assert f.one("SELECT status FROM publications WHERE id='pub_tonight'") == "SCHEDULED"
    f.page.unroute("**/publications/pub_tonight/cancel")
    f.page.locator("[data-pub=pub_tonight]").click()
    drawer.get_by_role("button", name="Зняти з розкладу").click()
    f.dialog("Зняти публікацію з розкладу?").get_by_role("button", name="Зняти з розкладу").click()
    expect(f.page.locator("[data-pub=pub_tonight]")).to_have_count(0)
    assert f.one("SELECT status FROM publications WHERE id='pub_tonight'") == "CANCELLED"
    f.open()
    f.page.evaluate("FW.planVideos(['var_b2'])")
    expect(f.dialog("Запланувати це відео").locator("[name=when]")).to_have_count(1)


@check
def the_way_is_chosen_with_open_eyes(f: Farm) -> None:
    f.open("videos", "simple")
    f.page.get_by_role("button", name="Створити відео").first.click()
    d = f.dialog("Створити відео")
    own, topic = d.locator("[data-way=own]"), d.locator("[data-way=topic]")
    expect(own).to_contain_text("Без моделі й ключа")
    expect(topic).to_contain_text("без оплати")
    expect(topic).to_contain_text("ще не перевірено")
    expect(topic).to_contain_text("не залишають цей ПК")
    f.broken("**/api/readiness*")
    f.open("videos", "simple")
    f.page.get_by_role("button", name="Створити відео").first.click()
    expect(topic).to_contain_text("перевірити ще раз")
    f.page.unroute("**/api/readiness*")
    topic.click()
    expect(topic).to_contain_text("без оплати")
    # Without a model the card says so before the click and leads to the connection. The own text stays open.
    f.page.route("**/api/readiness?goal=topic_ai*", lambda r: r.fulfill(json={"goal": "topic_ai", "status": "blocked", "title": "Підключити модель", "reason": "Потрібна модель", "next_action": {"label": "Підключити", "tab": "integrations", "key": "llm"}}))
    f.open("videos", "simple")
    f.page.get_by_role("button", name="Створити відео").first.click()
    expect(topic).to_contain_text("Підключити модель")
    topic.click()
    expect(f.page.locator("#view-system")).to_be_visible()


@check
def a_slow_refresh_does_not_wipe_typed_words(f: Farm) -> None:
    """The refresh begins before the person types and ends after: on a slow PC it took the typed name away."""
    f.open("videos/start")
    f.page.locator("#view-videos .first-run").wait_for()
    left = f.page.evaluate("""async () => {
      const load = FW.load, wait = ms => new Promise(done => setTimeout(done, ms));
      FW.load = async (...names) => { await wait(400); return load(...names); };
      document.activeElement?.blur();
      FW.backgroundRefresh();
      const field = Object.assign(document.createElement('input'), { value: 'Моя кухня' });
      document.querySelector('#view-videos .first-run').append(field);
      field.focus();
      await wait(1500);
      const typed = document.contains(field) && field.value;
      field.blur();
      FW.backgroundRefresh();
      await wait(1500);
      FW.load = load;
      return [typed, document.contains(field)];
    }""")
    assert left == ["Моя кухня", False], left  # the second refresh has nobody to disturb and works as before


@check
def the_first_cover_belongs_to_one_video(f: Farm) -> None:
    f.open()
    assert f.one("SELECT cover_path FROM variants WHERE id='var_b1'") is None
    f.page.evaluate("() => FW.coverStudio(FW.data.variants.find(v => v.id === 'var_b1'))")
    d = f.dialog("Студія обкладинки")
    d.get_by_role("button", name="Повернути попередню").click()
    expect(f.page.locator(".toast").last).to_contain_text("немає")
    d.get_by_role("button", name="Застосувати").click()
    expect(f.page.locator(".toast").last).to_contain_text("застосовано")
    shown = lambda v: f.page.request.get(f"{f.url}media/variant/{v}/cover").status
    assert f.one("SELECT cover_path FROM variants WHERE id='var_b1'") and shown("var_b1") == 200, "the first cover is not there"
    assert [shown(v) != 200 for v in ("var_a1", "var_a2", "var_b2")] == [True] * 3, "a neighbour got the cover"
    d.get_by_role("button", name="Повернути попередню").click()
    expect(f.page.locator(".toast").last).to_contain_text("раніше її не було")
    assert shown("var_b1") != 200


@check
def the_name_of_a_page_follows_the_mode(f: Farm) -> None:
    for mode, names in (("simple", ("Мої відео", "Огляд тижня")), ("pro", ("Відео", "Аналітика"))):
        for route, name in zip(("videos", "analytics"), names, strict=True):
            f.open(route, mode)
            expect(f.page.locator(f"#view-{route} h1").first).to_have_text(name)
            expect(f.page.locator("#nav a[aria-current]")).to_have_attribute("aria-label", name)
            assert f.page.title().startswith(name), f.page.title()
    f.page.locator("#ux-mode-switch").click()  # the heading changes with the switch, without another visit
    expect(f.page.locator("#view-analytics h1").first).to_have_text("Огляд тижня")


def main(names: list[str], checks: list = CHECKS) -> int:
    failed = []
    with tempfile.TemporaryDirectory(dir=BASE / ".cache", ignore_cleanup_errors=True) as tmp, sync_playwright() as pw, running(Path(tmp)) as url:
        edge = pw.chromium.launch(channel="msedge", headless=True)
        page = edge.new_page(viewport={"width": 1440, "height": 900})
        page.set_default_timeout(8000)
        expect.set_options(timeout=8000)
        crashes = []
        page.on("pageerror", lambda e: crashes.append(str(e)))
        page.on("request", lambda r: crashes.append("outside: " + r.url) if not r.url.startswith((url, "blob:", "data:", "about:")) else None)
        page.goto(url)
        seed(Path(tmp), page.request, url)
        for fn in checks:
            if names and fn.__name__ not in names:
                continue
            try:
                fn(Farm(page, Path(tmp), url))
                print("ok  ", fn.__name__, flush=True)
            except Exception as err:  # noqa: BLE001 - every check reports, the next one still runs
                line = next((x.lineno for x in reversed(traceback.extract_tb(err.__traceback__)) if x.filename in {__file__, fn.__code__.co_filename}), 0)
                failed.append(fn.__name__)
                print(f"FAIL {fn.__name__}:{line}", " ".join(str(err).split())[:260], flush=True)
            page.unroute_all()
        if crashes:
            failed.append("page errors")
            print("FAIL page errors", crashes[:5])
        edge.close()
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
