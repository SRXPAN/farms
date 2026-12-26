"""One place for every creation, and one video made step by step with a real local voice."""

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


def check_places(page) -> None:
    """A topic and a phone are added on the schema, a brand in the brand menu, the rest in «Створити»."""
    dialog, menu = page.locator("dialog.drawer[open]"), page.locator("#add-menu")
    forms = {"Відео": "Нове відео", "Канал": "Новий канал", "Офер": "Офер", "Проксі": "Маршрут проксі"}
    page.locator("#add").click()
    expect(menu.locator("[role=menuitem]")).to_have_text(list(forms))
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


def check_maker(page, root: Path, video: str) -> None:
    """Text, voice, video: every step keeps the work, a wrong length stops only the button."""
    open_page(page, "videos/" + video)
    maker = page.locator(".create")
    scenes = maker.locator(".cr-scene textarea")
    expect(scenes).to_have_count(6)
    screens(page, "maker text")
    assert_hygiene(page, root, "maker text")
    ahead = maker.get_by_role("button", name="Далі: голос")
    text = scenes.first.input_value()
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
    voices.nth(1).check()
    voice = voices.nth(1).get_attribute("value")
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
