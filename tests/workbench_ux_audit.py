"""The findings of the independent audit of 29.12.2026, each by the button that a person presses.

    adapters/publisher/camoufox_browser/.venv/Scripts/python.exe -X utf8 tests/workbench_ux_audit.py [name of a check ...]

The farm, the videos and the report are those of workbench_ux_actions.py. The montage is linked, because a pass over the queue
needs it. A check compares what is on the page with the answer of the core, the row in the base and the file.
"""

import hashlib
import re
import subprocess
import sys
from pathlib import Path

import workbench_ux_actions as ux
from playwright.sync_api import expect

ux.CHECKS.clear()
LINKED = ("adapters", "tools")
real = ux.running


def running(root: Path):
    return real(root, prepare=lambda r: [subprocess.run(["cmd", "/c", "mklink", "/J", str(r / n), str(ux.BASE / n)], check=True, capture_output=True) for n in LINKED])


def seconds(stamp: str) -> float:
    h, m, s = re.split(":", stamp.replace(",", "."))
    return int(h) * 3600 + int(m) * 60 + float(s)


@ux.check
def subtitles_are_saved_by_their_buttons(f: ux.Farm) -> None:
    """SRT and VTT hold the phrases of the film at their times, the film itself stays the same byte for byte."""
    film = f.root / "temp/film_a1/video.mp4"
    before = film.read_bytes()
    d = f.review("var_a1")
    for kind, mark in (("SRT", ","), ("VTT", ".")):
        with f.page.expect_download() as got:
            d.get_by_role("button", name=f"Окремі субтитри {kind}").click()
        assert got.value.suggested_filename.endswith("." + kind.lower()), got.value.suggested_filename
        text = Path(got.value.path()).read_text(encoding="utf8")
        assert text.startswith("WEBVTT") == (kind == "VTT"), text[:40]
        cues = re.findall(r"([\d:.,]+) --> ([\d:.,]+)\s+(.+)", text)
        assert [c[2].strip() for c in cues] == list(ux.PHRASES), cues
        assert [(seconds(a), seconds(b)) for a, b, _ in cues] == [(0, 2), (2, 4)] and mark in cues[0][0], cues
        expect(f.page.locator(".toast").last).to_contain_text(f"Окремі субтитри {kind} збережено")
    assert film.read_bytes() == before, "the film has changed"


def wait_idle(f: ux.Farm) -> dict:
    for _ in range(240):
        run = f.page.request.get(f.url + "api/run").json()
        if not run.get("running"):
            return run
        f.page.wait_for_timeout(250)
    raise AssertionError("the pass does not end")


@ux.check
def the_queue_asks_and_keeps_to_one_brand(f: ux.Farm) -> None:
    """Four approved videos of two brands wait. No press plans a post, and a folder is made for the brand on the screen."""
    a, b = (f.one("SELECT brand_id FROM variants WHERE id=?", v) for v in ("var_a1", "var_b1"))
    folders = lambda: sorted(p.parent.name for p in (f.root / "outbox").rglob("video.mp4"))
    f.open("canvas")
    f.page.evaluate("b => FW.setBrand(b)", a)
    press = lambda: f.page.locator(".schema-console-run").click()
    press()
    expect(f.page.locator(".toast").last).to_contain_text("Черга порожня")
    assert f.posts() == 0, "a press on an empty queue has planned posts"

    # A person plans one video of each brand. The dialog names the work of the brand on the screen only.
    for video in ("var_a1", "var_b1"):
        with ux.database(f.root) as db:
            account, platform = db.execute("SELECT id,platform FROM platform_accounts WHERE brand_id=(SELECT brand_id FROM variants WHERE id=?)", (video,)).fetchone()
            ux.insert(db, "publications", id="pub_" + video, variant_id=video, account_id=account, platform=platform, status="SCHEDULED",
                      scheduled_at="2099-01-01T10:00:00.000Z", created_at="2026-01-01T00:00:00.000Z", updated_at="2026-01-01T00:00:00.000Z")
    f.page.reload()
    f.page.evaluate("b => FW.setBrand(b)", a)
    press()
    d = f.dialog("Обробити чергу?")
    expect(d).to_contain_text("Лише для «Моя кухня»")
    expect(d).to_contain_text("1 публікація з розкладу")
    d.get_by_role("button", name="Скасувати").click()
    assert not folders() and f.posts() == 2, "a refusal has started the work"
    press()
    f.dialog("Обробити чергу?").get_by_role("button", name="Обробити").click()
    expect(f.page.locator(".toast").last).to_contain_text("Обробку запущено")
    run = wait_idle(f)
    assert not run.get("error"), run
    state = lambda v: f.one("SELECT status FROM publications WHERE variant_id=?", v)
    assert (folders(), state("var_a1"), state("var_b1"), f.posts()) == (["pub_var_a1"], "EXPORTED", "SCHEDULED", 2), (folders(), state("var_a1"), state("var_b1"), f.posts())

    f.page.evaluate("() => FW.setBrand('')")
    press()
    d = f.dialog("Обробити чергу?")
    expect(d).to_contain_text("Для всіх брендів")
    d.get_by_role("button", name="Обробити").click()
    wait_idle(f)
    assert (folders(), f.posts()) == (["pub_var_a1", "pub_var_b1"], 2), (folders(), f.posts())
    refused = f.page.request.post(f.url + "api/run", data={"dry_run": False, "brand_id": "brand_nobody"}, headers=ux.HEADERS)
    assert refused.status == 400 and b, refused.text()


def add_post(f: ux.Farm, video: str, status: str, **more) -> None:
    with ux.database(f.root) as db:
        if db.execute("SELECT 1 FROM publications WHERE variant_id=?", (video,)).fetchone():
            more["status"] = status
            db.execute(f"UPDATE publications SET {','.join(k + '=?' for k in more)} WHERE variant_id=?", (*more.values(), video))
            return
        account, platform = db.execute("SELECT id,platform FROM platform_accounts WHERE brand_id=(SELECT brand_id FROM variants WHERE id=?)", (video,)).fetchone()
        ux.insert(db, "publications", id="pub_" + video, variant_id=video, account_id=account, platform=platform, status=status,
                  scheduled_at="2026-01-02T10:00:00.000Z", created_at="2026-01-01T00:00:00.000Z", updated_at="2026-01-01T00:00:00.000Z", **more)


def card(f: ux.Farm, video: str):
    return f.page.locator(f".video-tile[data-video={video}]")


@ux.check
def a_post_is_called_what_it_is(f: ux.Farm) -> None:
    """A failed post is not «in the plan», and a post in doubt is looked at before another one is offered."""
    add_post(f, "var_a1", "FAILED", error_code="INVALID_MEDIA")
    add_post(f, "var_a2", "NEEDS_HUMAN", error_code="VERIFY_IF_PUBLISHED", commit_point_reached=1)
    side = f.review("var_a1").locator(".vr-side")
    expect(side).to_contain_text("Пост не вийшов")
    expect(side).not_to_contain_text("У розкладі")
    f.open()
    doubt, before = card(f, "var_a2"), f.posts()
    doubt.hover()
    expect(doubt).to_contain_text("Потрібна звірка")
    expect(doubt.get_by_role("button", name="Запланувати")).to_have_count(0)
    doubt.get_by_role("button", name="Перевірити пост").click()
    expect(f.dialog("Перевірте пост · @a")).to_be_visible()
    assert f.posts() == before, "looking at a post made another one"


@ux.check
def a_file_on_the_pc_is_checked_by_its_bytes(f: ux.Farm) -> None:
    """Another film of the same name and length is not «saved»."""
    saved = f.page.request.post(f.url + "api/variants/var_a1/export-local", data={"title": "Моє відео"}, headers=ux.HEADERS).json()
    path = Path(saved["saved_path"])
    assert path.is_file() and str(path).startswith(str(f.root)), path
    f.open()
    expect(card(f, "var_a1")).to_contain_text("Збережено на ПК")
    body = path.read_bytes()
    path.write_bytes(body[:-1] + bytes([body[-1] ^ 1]))
    f.open()
    expect(card(f, "var_a1")).to_contain_text("Файл на ПК змінено")
    expect(card(f, "var_a1")).not_to_contain_text("Збережено на ПК")
    path.unlink()
    f.open()
    expect(card(f, "var_a1")).to_contain_text("Файл переміщено")


def judged(f: ux.Farm, video: str) -> int:
    """The check of the present file, as a montage leaves it for a person."""
    folder = f.one("SELECT video_path FROM variants WHERE id=?", video)
    with ux.database(f.root) as db:
        script = db.execute("SELECT script_json FROM variants WHERE id=?", (video,)).fetchone()[0]
        db.execute("UPDATE variants SET status='REVIEW_BUFFER' WHERE id=?", (video,))
        db.execute("INSERT INTO video_decisions(variant_id,video_sha256,script_sha256,evidence_sha256,rules,state,score,checked,report,approval,created_at) VALUES(?,?,?,'','r','ready',90,100,'{}','','t')",
                   (video, hashlib.sha256(Path(folder).read_bytes()).hexdigest(), hashlib.sha256(script.encode()).hexdigest()))
        return db.execute("SELECT max(id) FROM video_decisions").fetchone()[0]


@ux.check
def only_the_seen_file_is_approved(f: ux.Farm) -> None:
    """The montage ends while the page stands open. Neither the button of the card nor the choice of several approves the new file."""
    status = lambda v: f.one("SELECT status FROM variants WHERE id=?", v)
    for video in ("var_a1", "var_a2"):
        judged(f, video)
    f.open()
    for video in ("var_a1", "var_a2"):
        expect(card(f, video)).to_contain_text("На перевірці")
        judged(f, video)
    card(f, "var_a1").hover()
    card(f, "var_a1").get_by_role("button", name="Схвалити").click()
    expect(f.page.locator(".toast").last).to_contain_text("змінився після перевірки")
    assert status("var_a1") == "REVIEW_BUFFER", "a file that nobody has seen is approved"
    card(f, "var_a1").hover()
    card(f, "var_a1").get_by_role("button", name="Схвалити").click()  # the page has shown the new one
    expect(card(f, "var_a1")).not_to_contain_text("На перевірці")
    assert status("var_a1") == "READY"

    judged(f, "var_a1")
    f.open()
    judged(f, "var_a2")
    f.page.get_by_role("button", name="Вибрати").first.click()
    for video in ("var_a1", "var_a2"):
        card(f, video).locator(".video-card").click()
    f.page.locator(".gallery-bar, .pick-bar").get_by_role("button", name=re.compile("^Схвалити")).click()
    f.page.get_by_role("dialog").get_by_role("button", name="Схвалити").click()
    expect(f.page.locator(".toast").last).to_contain_text("збоїв: 1")
    assert (status("var_a1"), status("var_a2")) == ("READY", "REVIEW_BUFFER"), (status("var_a1"), status("var_a2"))


@ux.check
def a_form_does_not_lose_typed_words(f: ux.Farm) -> None:
    """Escape, the cross and a click past the window ask first. An untouched form closes at once."""
    f.open("canvas")
    form = lambda: f.dialog("Нова тема")
    ask = f.dialog("Закрити без збереження?")
    f.page.evaluate("() => { FW.topicForm(); }")
    form().wait_for()
    f.page.keyboard.press("Escape")
    expect(form()).to_have_count(0)
    f.page.evaluate("() => { FW.topicForm(); }")
    form().locator("[name=query]").press_sequentially("Чому кіт муркоче")
    for way in ("Escape", "cross", "outside"):
        if way == "Escape":
            f.page.keyboard.press("Escape")
        elif way == "cross":
            form().get_by_role("button", name="Закрити").click()
        else:
            f.page.mouse.click(5, 300)
        ask.get_by_role("button", name="Скасувати").click()
        expect(form().locator("[name=query]")).to_have_value("Чому кіт муркоче")
    f.page.keyboard.press("Escape")
    ask.get_by_role("button", name="Закрити", exact=True).last.click()
    expect(form()).to_have_count(0)
    assert f.one("SELECT count(*) FROM topics") == 2


@ux.check
def a_feed_button_asks_its_own_feed(f: ux.Farm) -> None:
    asked = []
    with ux.database(f.root) as db:
        for brand, name in db.execute("SELECT id,name FROM brands").fetchall():
            ux.insert(db, "brand_feeds", id="feed_" + brand[-6:], brand_id=brand, provider="hackernews", target="", geo="US", status="ACTIVE", auto_draft=1,
                      created_at="2026-01-01T00:00:00.000Z", updated_at="2026-01-01T00:00:00.000Z")
    mine = f.one("SELECT id FROM brand_feeds WHERE brand_id=(SELECT brand_id FROM variants WHERE id='var_a1')")
    f.page.route("**/api/feeds/poll", lambda r: (asked.append(r.request.post_data_json), r.fulfill(json={"polled": 1, "added": 0, "promoted": 0})))
    f.open("canvas")
    f.page.evaluate("id => FW.openNode('feed:' + id)", mine)
    f.page.get_by_role("button", name="Опитати фід").first.click()
    expect(f.page.locator(".toast").last).to_contain_text("Нових ідей: 0")
    assert asked == [{"feed_id": mine}], asked


@ux.check
def a_voice_is_heard_in_the_chosen_language(f: ux.Farm) -> None:
    """Both brands of the farm are Ukrainian. A new English project is read by an English voice of this computer."""
    say = lambda **body: f.page.request.post(f.url + "api/studio/tts-preview", data=body, headers=ux.HEADERS, timeout=120000)
    heard = say(language="en-US")
    assert heard.ok, heard.text()
    voice = heard.json()
    assert voice["duration_ms"] > 1000 and not voice["voice"].startswith("uk"), voice
    assert f.page.request.get(f.url + voice["audio"].lstrip("/")).ok
    assert say(language="xx-XX").status == 400 or not say(language="xx-XX").ok


if __name__ == "__main__":
    ux.running = running
    sys.exit(ux.main(sys.argv[1:]))
