"""Small buttons of the connections that no other suite presses: each one is pressed and its effect is read.

    adapters/publisher/camoufox_browser/.venv/Scripts/python.exe -X utf8 tests/workbench_ux_helpers.py [check ...]

The screen is the real one, the answers of Meta, Telegram and Windows are prepared here: no message, window or key leaves the test.
What the core does with the same requests is checked by api_copies_test.go, api_programs_test.go, api_social_test.go, api_telegram_test.go.
"""

import json
import sys
import tempfile
from pathlib import Path

from playwright.sync_api import Page, expect, sync_playwright
from workbench_connections import blank, farm
from workbench_farm import BASE
from workbench_ux_controls import PANEL, attempt, go, seeded, service

DAY = "2027-02-26T10:00:00.000Z"
LINK = {"id": "one", "stage": "open", "guest": False, "bot": {"username": "farm_bot"}, "url": "https://t.me/farm_bot?start=abc",
        "command": "/start abc", "qr": ["101", "010", "101"], "expires_at": DAY}


def heard(page: Page, path: str, answer: dict) -> list:
    """The request stops here. What was asked is returned, the screen gets the prepared answer."""
    asked = []
    page.route("**/api/" + path, lambda r: (asked.append(r.request.post_data_json), r.fulfill(json=answer)))
    return asked


def connected(page: Page, name: str) -> None:
    def answer(route) -> None:
        reply = route.fetch()
        body = reply.json()
        on = {**(body.get("connection") or {}), "on": True, "kind": "ok", "account": "@farm", "checked_at": DAY}
        if "check=" in route.request.url:
            body["connection"] = on
        else:
            body["connections"][name] = on
        route.fulfill(response=reply, body=json.dumps(body))

    page.route("**/api/integrations?check=" + name.replace(":", "%3A"), answer)
    page.route("**/api/integrations", answer)
    page.evaluate("FW.connections.load()")


def clipboard(page: Page) -> None:
    page.evaluate("() => { window.copied = []; navigator.clipboard.writeText = async text => { window.copied.push(text); }; }")


def tracker_keys_are_copied(page: Page, url: str) -> None:
    go(page, url, "system/integrations")
    clipboard(page)
    panel = service(page, "tracker")
    panel.get_by_role("button", name="Створити ключі").click()
    lines = panel.locator(".line", has=page.get_by_role("button", name="Ключ", exact=True))
    expect(lines).to_have_count(3)
    for line in lines.all():
        line.get_by_role("button", name="Назва", exact=True).click()
        line.get_by_role("button", name="Ключ", exact=True).click()
    copied = page.evaluate("window.copied")
    names, keys = copied[::2], copied[1::2]
    assert names == ["TRACKER_PULL_TOKEN", "TRACKER_SIGNING_SECRET", "TRACKER_POSTBACK_TOKEN"], names
    assert len(set(keys)) == 3 and all(len(k) == 48 for k in keys), "three different keys are needed"
    typed = {n: panel.locator(f"[name={n}]").input_value() for n in names[:2]}
    assert typed == dict(zip(names[:2], keys[:2], strict=True)), "the copied key differs from the one that is saved"
    assert not any(k in panel.inner_text() for k in keys), "a key is readable on the screen"


def password_file_is_shown(page: Page, url: str) -> None:
    go(page, url, "system/integrations")
    connected(page, "backup:restic")
    asked = heard(page, "maintenance/copies/password", {"ok": True})
    service(page, "backup:restic").get_by_role("button", name="Показати файл із паролем").click()
    expect(page.locator(".toast").last).to_contain_text("Відкрито папку з файлом")
    assert asked == [{}], asked


def a_file_is_chosen(page: Page, url: str) -> None:
    """Each chooser asks for its own field, the answer lands there, a closed window changes nothing."""
    go(page, url, "system/integrations")
    want = {"backup:restic": ["RESTIC_PATH", "RESTIC_PASSWORD_FILE"], "backup:copy": ["BACKUP_COPY_DIR"], "meta:instagram": ["META_MEDIA_DIR"]}
    for name, keys in want.items():
        panel = service(page, name)
        for more in panel.locator("details:not([open]) > summary").all()[::-1]:
            more.click()
        for key in keys:
            place = "C:\\Приклад\\" + key.lower()
            field = panel.locator(f"[name={key}]")
            choose = panel.locator(".int-find", has=page.locator(f"[name={key}]")).get_by_role("button", name="Вибрати")
            asked = heard(page, "integrations/pick", {"field": key, "path": place})
            choose.click()
            expect(field).to_have_value(place)
            page.unroute("**/api/integrations/pick")
            heard(page, "integrations/pick", {"field": key, "path": ""})
            with page.expect_response("**/api/integrations/pick"):
                choose.click()
            expect(field).to_have_value(place)
            page.unroute("**/api/integrations/pick")
            assert asked == [{"field": key, "value": ""}], asked
        page.evaluate("FW.closeAll()")


def a_key_is_renewed(page: Page, url: str) -> None:
    go(page, url, "system/integrations")
    connected(page, "meta:threads")
    view = {"channel": None, "account": "@farm", "confirmed": True, "renewable": True, "key": {"until": DAY, "trouble": "немає мережі"}}
    page.route("**/api/integrations/channel?*", lambda r: r.fulfill(json=view))
    asked = heard(page, "integrations/renew", {**view, "key": {"until": "2027-04-20T10:00:00.000Z"}})
    panel = service(page, "meta:threads")
    expect(panel).to_contain_text("Продовжити строк поки не вдалося: немає мережі")
    panel.get_by_role("button", name="Продовжити зараз").click()
    expect(panel).to_contain_text("Ключ діє до 20 квітня 2027")
    expect(panel).not_to_contain_text("не вдалося")
    assert asked == [{"check": "meta:threads"}], asked


def telegram_buttons_answer(page: Page, url: str) -> None:
    go(page, url, "system/integrations")
    clipboard(page)
    state = page.evaluate("FW.get('telegram')")
    ready = {**state, "connection": {"on": True, "kind": "ok", "account": "@farm_bot"}, "state": {"kind": "", "text": ""}, "chat": "private",
             "people": [], "people_error": "Список людей пошкоджено", "link": None}
    now = [state]
    page.route("**/api/telegram", lambda r: r.fulfill(json=now[0]))
    page.evaluate("FW.telegram.open('Telegram')")
    panel = page.locator(PANEL)
    panel.locator("button", has_text="Створити бота").first.click()
    panel.get_by_role("button", name="Скопіювати команду").click()
    page.evaluate("FW.closeAll()")

    now[0] = ready
    people = heard(page, "telegram/people", {**ready, "people_error": ""})
    relink = heard(page, "telegram/link", {**ready, "link": LINK})
    group = heard(page, "integrations", {"ok": True})
    page.evaluate("FW.telegram.open('Telegram')")
    panel.get_by_role("button", name="Очистити список").click()
    expect(panel.get_by_role("button", name="Очистити список")).to_have_count(0)
    assert people == [{"reset": True}], people
    panel.locator("summary", has_text="Надсилати в групу").click()
    panel.get_by_label("Номер групи").fill("-1001234567890")
    with page.expect_response("**/api/integrations"):
        panel.get_by_role("button", name="Перевірити й зберегти").click()
    assert {"check": "telegram", "values": {"TELEGRAM_CHAT_ID": "-1001234567890"}} in group, group

    panel.get_by_role("button", name="Змінити акаунт").click()
    now[0] = {**ready, "link": LINK}
    assert relink == [{}], relink
    panel.get_by_role("button", name="Скопіювати", exact=True).click()
    panel.locator("summary", has_text="Кнопки «Запустити» немає").click()
    panel.get_by_role("button", name="Скопіювати рядок").click()
    assert page.evaluate("window.copied") == ["/newbot", LINK["url"], LINK["command"]], page.evaluate("window.copied")

    now[0] = {**ready, "link": {**LINK, "stage": "expired"}}
    renewed = heard(page, "telegram/link/renew", {**ready, "link": {**LINK, "id": "two"}})
    panel.get_by_role("button", name="Нове посилання").click()
    now[0] = {**ready, "link": {**LINK, "id": "two"}}
    assert renewed == [{"id": "one"}], renewed
    cancelled = heard(page, "telegram/link/cancel", ready)
    now[0] = ready
    panel.get_by_role("button", name="Скасувати").click()
    expect(panel.get_by_role("button", name="Замінити ключ")).to_be_visible()
    assert cancelled == [{}], cancelled


def pages_lead_to_their_panels(page: Page, url: str) -> None:
    """The remaining buttons of the page itself open what they name."""
    go(page, url, "system/integrations")
    page.locator("#view-system").get_by_role("button", name="Центр витрат").click()
    expect(page.locator("dialog[open]")).to_contain_text("витрат")
    page.evaluate("FW.closeAll()")
    page.locator("#view-system").get_by_role("button", name="Додати проксі").click()
    expect(page.locator(f"{PANEL} [name=address]")).to_be_visible()
    page.locator(PANEL).get_by_role("button", name="Закрити", exact=True).last.click()
    expect(page.locator(PANEL)).to_have_count(0)


def a_refusal_is_told_and_leaves_a_way(page: Page, url: str) -> None:
    """A draft that does not open keeps its words, a video with the voice of its author asks for no lines."""
    go(page, url, "videos")
    page.evaluate("FW.load('variants')")
    draft = page.evaluate("FW.data.variants.find(v => v.status === 'MUTATED' && FW.json(v.script_json).scenes?.length)")
    assert draft, "the farm has no draft with a text"
    path = f"**/api/variants/{draft['id']}/storyboard"
    page.route(path, lambda r: r.fulfill(status=409, json={"error": "перевірка"}))
    page.evaluate("id => { FW.go('videos/' + id); window.copied = []; navigator.clipboard.writeText = async text => { window.copied.push(text); }; }", draft["id"])
    view = page.locator("#view-videos")
    expect(view).to_contain_text("Текст не відкрився")
    view.get_by_role("button", name="Скопіювати текст").click()
    expect(page.locator(".toast").last).to_contain_text("Скопійовано")
    copied, first = page.evaluate("window.copied[0]"), json.loads(draft["script_json"])["scenes"][0]["narration"]
    assert first in copied, copied
    view.locator("summary", has_text="Збережений текст").click()
    expect(view.locator(".cr-kept")).to_contain_text(first)
    page.unroute(path)
    with page.expect_request(path):
        view.get_by_role("button", name="Спробувати ще раз").click()

    plans = []
    page.route("**/api/studio/voice/plan", lambda r: (plans.append(1), r.continue_()))
    donor = page.evaluate("FW.data.brands[0].id")

    def studio(route) -> None:
        reply = route.fetch()
        body = reply.json()
        body["input"]["script"]["author_voice"] = True
        route.fulfill(response=reply, json=body)

    page.route("**/api/studio/node?type=voice*", studio)
    page.evaluate("brand => { FW.openNodeStudio({type: 'voice', brand}); }", donor)
    expect(page.locator("dialog.node-studio[open]")).to_contain_text("звучить голос автора")
    page.wait_for_timeout(600)
    assert not plans, "the plan was asked for a video without lines"
    page.evaluate("FW.closeAll()")


CHECKS = [tracker_keys_are_copied, password_file_is_shown, a_file_is_chosen, a_key_is_renewed, telegram_buttons_answer, pages_lead_to_their_panels]


def main(names: list[str]) -> int:
    with tempfile.TemporaryDirectory(dir=BASE / ".cache", ignore_cleanup_errors=True) as tmp:
        blank(Path(tmp))
        with farm(Path(tmp)) as (url, _), sync_playwright() as p:
            browser = p.chromium.launch(channel="msedge", headless=True)
            done = [attempt(browser, fn, url) for fn in CHECKS if not names or fn.__name__ in names]
    if not names or a_refusal_is_told_and_leaves_a_way.__name__ in names:  # this one needs drafts
        with seeded() as url, sync_playwright() as p:
            done.append(attempt(p.chromium.launch(channel="msedge", headless=True), a_refusal_is_told_and_leaves_a_way, url))
    return 0 if done and all(done) else 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
