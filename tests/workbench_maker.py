"""One place for every creation, and one video made step by step with a real local voice."""

import json
from pathlib import Path

from playwright.sync_api import expect
from workbench_dom import assert_hygiene, assert_layout
from workbench_farm import database

SCREENS = ((1440, 900), (768, 1024), (390, 844))


def screens(page, label: str) -> None:
    for w, h in SCREENS:
        page.set_viewport_size({"width": w, "height": h})
        assert_layout(page, label)
    page.set_viewport_size({"width": 1440, "height": 900})


def open_page(page, route: str) -> None:
    page.evaluate("route => { location.hash = route; }", route)
    mode = route.split("/", maxsplit=1)[0]
    page.locator(f"#view-{mode}:not([aria-busy]):visible").wait_for()


def leave_filled(page, form) -> None:
    """Escape asks before a filled form is lost. «Скасувати» keeps the words, «Закрити» ends it."""
    ask = page.get_by_role("dialog", name="Закрити без збереження?")
    for answer in ("Скасувати", "Закрити"):
        page.keyboard.press("Escape")
        ask.get_by_role("button", name=answer, exact=True).last.click()
        expect(ask).to_have_count(0)
        expect(form).to_have_count(1 if answer == "Скасувати" else 0)


def check_first_brand(page) -> None:
    """Without a brand every way in leads to the one place where a brand is made."""
    for start in ("compass", "topic", "channel"):
        if start == "compass":
            page.locator(".compass-cta").click()
        elif start == "topic":
            page.locator(".node[data-node='add:topic']").click()
        else:
            page.locator("#add").click()
            page.locator("#add-menu").get_by_role("menuitem", name="Канал", exact=True).click()
        expect(page.locator("#brand-new")).to_be_focused()
        expect(page.locator("dialog[open]")).to_have_count(0)
        page.keyboard.press("Escape")
        expect(page.locator("#brand-menu")).to_be_hidden()


def check_logo(page) -> None:
    """The wordmark always leads to the schema, with nothing open over it. The removed first page is gone everywhere."""
    schema = page.locator("#view-canvas")
    for route in ("videos", "analytics", "system/build", "home", "dashboard"):
        page.evaluate("route => { location.hash = route; }", route)
        page.locator("main > .view:not([aria-busy]):visible").wait_for()
        expect(page.get_by_text("Про що зробити відео?")).to_have_count(0)
        page.locator(".logo").click()
        expect(schema).to_be_visible()
        assert page.evaluate("location.hash") == "#canvas"
    page.locator(".node[data-node='voice'] strong").click()
    expect(page.locator("#inspector.open")).to_be_visible()
    page.locator(".logo").click()
    expect(page.locator("#inspector.open")).to_have_count(0)
    expect(page.locator("#view-home, img[src*='mascot']")).to_have_count(0)
    print("Logo leads to the schema, the first page is gone OK", flush=True)


def check_places(page, errors: list) -> None:
    """A topic and a phone are added on the schema, a brand in the brand menu, the rest in «Створити»."""
    dialog, menu = page.locator("dialog.drawer[open]"), page.locator("#add-menu")
    forms = {"Відео": "Нове відео", "Канал": "Новий канал", "Офер": "Офер", "Проксі": "Маршрут проксі"}
    page.locator("#add").click()
    expect(menu.locator("[role=menuitem]")).to_have_text(["Відео", "Відео з мого тексту", "Канал", "Офер", "Проксі"])
    page.keyboard.press("Escape")
    for name, title in forms.items():
        page.locator("#add").click()
        menu.get_by_role("menuitem", name=name, exact=True).click()
        expect(dialog.locator("h2")).to_have_text(title)
        page.keyboard.press("Escape")
        expect(dialog).to_have_count(0)
    for node, title in (("add:topic", "Нова тема"), ("add:phone", "Сканувати телефон")):
        card = page.locator(f".node[data-node='{node}']")
        expect(card).to_have_count(1)
        card.click()
        expect(dialog.locator("h2")).to_have_text(title)
        page.keyboard.press("Escape")
        expect(dialog).to_have_count(0)
    # The palette opens the same forms and knows nothing of the removed page.
    for name, title in (*forms.items(), ("Тема", "Нова тема"), ("Бренд", "Новий бренд"), ("Телефон", "Сканувати телефон")):
        page.keyboard.press("Control+k")
        page.locator(".pal-input").fill("Додати: " + name)
        page.locator(".pal-item[aria-selected=true]").filter(has_text="Додати: " + name).wait_for()
        page.keyboard.press("Enter")
        expect(dialog.locator("h2")).to_have_text(title)
        page.keyboard.press("Escape")
        expect(dialog).to_have_count(0)
    page.keyboard.press("Control+k")
    page.locator(".pal-input").fill("Головна")
    expect(page.locator(".pal-item", has_text="Головна")).to_have_count(0)
    page.keyboard.press("Escape")
    # From another section a pointer lights up the card and opens nothing.
    open_page(page, "videos")
    page.evaluate("FW.showPlace('topic')")
    expect(page.locator(".node.guide-focus")).to_have_attribute("data-node", "add:topic")
    expect(dialog).to_have_count(0)
    print("One place for every creation, the palette opens the same forms OK", flush=True)
    open_page(page, "canvas")
    check_video_form(page, errors)


def check_video_form(page, errors: list) -> None:
    """A topic from the list or a new name, a direction, a mode and a number: one order. Nothing is really started here."""
    orders, seen = [], len(errors)

    def refuse(route) -> None:
        orders.append(route.request.post_data_json)
        route.fulfill(
            status=409,
            content_type="application/json",
            body=json.dumps({"ok": False, "error": "Програма зайнята"}),
        )

    page.route("**/api/videos/start", refuse)
    page.locator("#add").click()
    page.locator("#add-menu").get_by_role("menuitem", name="Відео", exact=True).click()
    form = page.locator("dialog.drawer[open]")
    topic, start = (
        form.get_by_role("combobox", name="Тема", exact=True),
        form.locator(".drawer-footer .primary"),
    )
    options = form.locator(".combo-menu [role=option]")
    expect(form.locator(".drawer-footer button")).to_have_text(
        ["Скасувати", "Запустити"]
    )
    known = topic.input_value()
    topic.click()
    expect(options.first).to_be_visible()
    expect(form.locator(".combo-new")).to_have_count(0)
    # Another case and other spaces are still the same topic.
    topic.fill("  " + known.upper() + " ")
    expect(form.locator(".combo-new")).to_have_count(0)
    topic.fill("Зовсім нова тема")
    expect(options).to_have_text(["+ Створити нову тему «Зовсім нова тема»"])
    # Escape closes the list, the form stays.
    page.keyboard.press("Escape")
    expect(options).to_have_count(0)
    expect(form).to_have_count(1)
    form.get_by_label("Про що саме це відео").fill("3 секретні механіки поліції")
    form.locator(".ns-card", has_text="Показати готове").click()
    form.locator(".field:has(.genre-note) .ui-select-btn").click()
    page.locator(".ui-select-opt:visible", has_text="Міф").click()
    form.locator(".field", has_text="Показ").locator(".ui-select-btn").last.click()
    page.locator(".ui-select-opt:visible", has_text="Ведучий").click()
    more, less = (
        form.get_by_role("button", name="Більше відео"),
        form.get_by_role("button", name="Менше відео"),
    )
    expect(less).to_be_disabled()
    for _ in range(9):
        more.click()
    expect(more).to_be_disabled()
    expect(start).to_have_text("Запустити (10)")
    for _ in range(7):
        less.click()
    expect(start).to_have_text("Запустити (3)")
    assert_layout(page, "video form")
    start.click()
    expect(form.get_by_role("alert")).to_contain_text("зайнята")
    expect(topic).to_have_value("Зовсім нова тема")
    topic.fill(known)
    page.keyboard.press("Enter")
    with page.expect_response("**/api/videos/start"):
        start.click()
    expect(start).to_be_enabled()
    page.unroute("**/api/videos/start")
    # The two refusals above are the only errors this check may cause.
    assert all("409" in str(e) for e in errors[seen:]), errors[seen:]
    del errors[seen:]
    assert len(orders) == 2, orders
    assert (
        orders[0]["topic_query"] == "Зовсім нова тема" and "topic_id" not in orders[0]
    )
    assert (orders[0]["mode"], orders[0]["count"], orders[0]["story_angle"]) == (
        "auto",
        3,
        "3 секретні механіки поліції",
    )
    # The genre and the show are a one-off choice of this order.
    assert (orders[0]["genre"], orders[0]["show_style"]) == ("myths", "host"), orders[0]
    assert orders[1]["topic_id"] and "topic_query" not in orders[1]
    check_research_refusal(page, form, topic, start)
    leave_filled(page, form)
    print("Video form: topic, direction, mode and number in one order OK", flush=True)


def check_research_refusal(page, form, topic, start) -> None:
    """Without proven facts the order never leaves the form. The page about the bus is fictional."""
    orders, asked = [], []
    claim = {
        "id": "F1",
        "text": "Автобус №7 нібито змінить маршрут.",
        "status": "uncertain",
        "reason": "Чутка або непідтверджене повідомлення",
        "proofs": [{"source": "S1", "fragment": "utf8:0-9", "quote": "Автобус"}],
    }
    source = {
        "id": "S1",
        "source_url": "https://city.example.org/bus",
        "domain": "city.example.org",
        "published_date": "2026-12-26",
    }
    report = {
        "kind": "news",
        "ready": False,
        "as_of": "2026-12-27T10:00:00.000Z",
        "valid_until": "2026-12-27T10:05:00.000Z",
        "warnings": ["Перевірених фактів: 0 із потрібних 2."],
        "sources": [source],
        "claims": [claim],
    }

    def answer(route) -> None:
        asked.append(route.request.post_data_json)
        body = {"topic_id": "topic_x", "revision": 1, "report": report}
        route.fulfill(
            status=200, content_type="application/json", body=json.dumps(body)
        )

    page.route("**/api/research", answer)
    page.route("**/api/videos/start", lambda r: (orders.append(1), r.abort()))
    topic.fill("Автобус №7")
    page.keyboard.press("Escape")
    form.locator(".e1-panel > summary").click()
    form.get_by_text("Перевіряти джерела перед сценарієм").click()
    form.locator(".e1-fields textarea").fill("https://city.example.org/bus")
    start.click()
    expect(form.locator(".e1-result")).to_contain_text("Потрібні докази")
    expect(form.locator(".e1-claim")).to_contain_text("Сумнів")
    expect(form.locator(".e1-claim a")).to_have_text("city.example.org")
    expect(form.locator(".e1-fields textarea")).to_have_value(
        "https://city.example.org/bus"
    )
    expect(start).to_be_enabled()
    assert_layout(page, "research panel")
    assert not orders and asked[0]["settings"]["urls"] == [source["source_url"]], asked
    page.unroute("**/api/research")
    page.unroute("**/api/videos/start")


def check_keys(page) -> None:
    """The key of a service is asked as a password and the focus returns to its card."""
    open_page(page, "system/integrations")
    system = page.locator("#view-system")
    system.get_by_role("button", name="Pexels").click()
    expect(page.locator("dialog.drawer[open] input[name=PEXELS_API_KEY]")).to_have_attribute("type", "password")
    page.keyboard.press("Escape")
    expect(system.locator("[data-key='stocks:pexels'] button")).to_be_focused()


def check_studios(page) -> None:
    """Every setting of a studio is on the screen at once and nothing overflows."""
    page.evaluate("FW.load('brands')")
    brand = page.evaluate("FW.data.brands[0].id")
    studio = page.locator("dialog.node-studio[open]")
    for kind in ("scout", "script", "voice", "render", "qc"):
        page.evaluate("t => { FW.openNodeStudio(t); }", {"type": kind, "brand": brand})
        studio.locator(".ns-settings .ns-group").first.wait_for()
        expect(studio.locator(".ns-col:visible")).to_have_count(3)
        expect(studio.get_by_text("Більше налаштувань")).to_have_count(0)
        for col in studio.locator(".ns-col-body").all():
            assert col.evaluate("el => el.childElementCount > 0 && el.scrollWidth <= el.clientWidth + 1"), kind
        page.keyboard.press("Escape")
        expect(studio).to_have_count(0)
    print("Edit windows: three columns with every setting OK", flush=True)


def check_script_node(page, card, panel) -> None:
    """The card, the inspector and the studio show the same draft and the same number of drafts."""
    hook = card.locator(".node-hook").inner_text()
    expect(panel.locator(".script-preview .quick-hook")).to_have_text(hook)
    expect(card).to_contain_text("1 чернетка")
    expect(panel).to_contain_text("1 чернетка")
    panel.locator(".script-preview").click()
    studio = page.locator("dialog.node-studio[open]")
    expect(studio.locator(".st-hook .st-beat-text")).to_have_text(hook)
    expect(studio).to_contain_text("Чернетки · 1")
    expect(studio.locator(".sc-source[aria-pressed=true]")).to_have_count(1)
    expect(studio.get_by_role("button", name="Згенерувати сценарій")).to_be_enabled()
    expect(studio.get_by_role("button", name="Схвалити")).to_be_enabled()
    expect(studio.get_by_role("button", name="Перевірити")).to_have_count(0)
    page.keyboard.press("Escape")
    expect(studio).to_have_count(0)
    print("Script node: one draft in the card, inspector and studio OK", flush=True)


def check_maker(page, root: Path, video: str) -> None:
    """Text, voice, video: every step keeps the work, a wrong length stops only the button."""
    open_page(page, "videos/" + video)
    maker = page.locator(".create")
    scenes = maker.locator(".cr-scene textarea")
    expect(scenes).to_have_count(6)
    screens(page, "maker text")
    assert_hygiene(page, root, "maker text")
    ahead = maker.get_by_role("button", name="Далі: голос")
    # Every take of Piper is a little different: the seeded text alone lasts 19.9-20.5 s with a limit of 20.5 s.
    text = scenes.first.input_value().rstrip(".") + ", even on a quiet night."
    scenes.first.fill("Short.")
    for i in range(1, 6):
        scenes.nth(i).fill("Too short.")
    expect(ahead).to_be_disabled()
    expect(maker.locator(".cr-foot")).to_contain_text("Закороткий текст")
    for i in range(6):
        scenes.nth(i).fill(text)
    maker.get_by_label("Напис на початку відео").fill("My own first line")
    maker.get_by_role("button", name="Замінити кадр сцени 1").click()
    page.locator("dialog[open] .shot-choice:not([disabled]):not(.active)").first.click()
    ahead.click()

    voices = maker.locator(".cr-voice input")
    voices.first.wait_for()
    screens(page, "maker voice")
    assert_hygiene(page, root, "maker voice")
    with database(root) as db:
        script, hold = db.execute("SELECT script_json,storyboard_hold FROM variants WHERE id=?", (video,)).fetchone()
    assert "My own first line" in script and hold == 1
    # Only a voice of this computer: the network ones would leave it, even for a test phrase.
    voice = "en_US-lessac-medium"
    maker.locator(f'.cr-voice input[value="{voice}"]').check()
    # Another page and back: the choice is still here.
    open_page(page, "videos")
    open_page(page, "videos/" + video)
    expect(maker.locator(".cr-voice input:checked")).to_have_value(voice)
    maker.get_by_role("button", name="Зробити відео").click()
    expect(maker.locator(".cr-work")).to_be_visible()
    expect(maker.get_by_role("button", name="Схвалити")).to_be_visible(timeout=180000)
    maker.get_by_role("button", name="Дивитися відео").click()
    expect(maker.locator("video")).to_have_js_property("readyState", 4)
    maker.locator("video").evaluate("v => v.pause()")
    screens(page, "maker result")
    maker.get_by_role("button", name="Схвалити").click()
    expect(maker).to_contain_text("Відео схвалено")
    with database(root) as db:
        assert db.execute("SELECT status FROM variants WHERE id=?", (video,)).fetchone() == ("READY",)
    print("Maker: text -> voice -> real video -> approval OK", flush=True)
