"""The short version of the Workbench: what a newcomer sees, and one video made step by step with a real local voice."""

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


def check_settings(page, root: Path) -> None:
    """The simple mode has four short tabs of settings. One switch of the account menu brings the schema and the rest."""
    open_page(page, "home")
    page.evaluate("localStorage.setItem('fastcore.expert', 'false')")
    page.reload()
    schema = page.locator("#nav a[data-view='canvas']")
    expect(schema).to_be_hidden()
    home = page.locator("#nav a[data-view='home']")
    expect(home).to_be_visible()
    expect(page.locator("#nav a:visible")).to_have_count(4)
    page.locator("#add").click()
    expect(page.locator("#add-menu [role=menuitem]")).to_have_count(4)
    page.keyboard.press("Escape")
    open_page(page, "system")
    system = page.locator("#view-system")
    expect(system.locator(".subnav a")).to_have_text(["Огляд", "Інтеграції та ключі", "Сховище і служби", "Збірка та оновлення"])
    for route in ("system", "system/integrations", "system/storage", "system/build"):
        open_page(page, route)
        screens(page, route)
        assert_hygiene(page, root, route)
    open_page(page, "system/components")  # a direct link still opens a rare tab
    expect(system.locator(".subnav a[aria-current=page]")).to_have_text("Компоненти і TTS")
    open_page(page, "system/integrations")
    system.get_by_role("button", name="Pexels").click()
    key = page.locator("dialog.drawer[open] input[name=PEXELS_API_KEY]")
    expect(key).to_have_attribute("type", "password")
    page.keyboard.press("Escape")
    expect(system.locator("[data-key='stocks:pexels'] button")).to_be_focused()
    for on in (True, False):
        page.locator("#account").click()
        page.locator("#account-menu #expert").click()
        page.keyboard.press("Escape")
        expect(schema).to_be_visible(visible=on)
        expect(home).to_be_visible(visible=not on)
    expect(page.locator("#health.warn")).to_have_count(0)
    print("Settings: tabs of the simple mode, keys and the expert switch OK", flush=True)


def check_studios(page) -> None:
    """The main settings are open, the rare ones are one press away and nothing overflows."""
    page.evaluate("FW.load('brands')")
    brand = page.evaluate("FW.data.brands[0].id")
    studio = page.locator("dialog.node-studio[open]")
    for kind in ("scout", "script", "voice", "render", "qc"):
        page.evaluate("t => { FW.openNodeStudio(t); }", {"type": kind, "brand": brand})
        studio.locator(".ns-settings .ns-more").first.wait_for()
        expect(studio.locator(".ns-more[open]")).to_have_count(0)
        expect(studio.locator(".ns-input")).to_be_visible(visible=kind not in {"voice", "render"})
        studio.locator(".ns-settings .ns-more > summary").last.click()
        for col in studio.locator(".ns-col-body:visible").all():
            assert col.evaluate("el => el.childElementCount > 0 && el.scrollWidth <= el.clientWidth + 1"), kind
        page.keyboard.press("Escape")
        expect(studio).to_have_count(0)
    print("Edit windows: main settings first, the rest on request OK", flush=True)


def check_maker(page, root: Path, video: str) -> None:
    """Text, voice, video: every step keeps the work, a wrong length stops only the button."""
    open_page(page, "home/" + video)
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
    maker.locator(".mc-option", has_text="Фоксі").click()
    expect(maker.locator(".cr-host")).to_have_attribute("src", "/media/mascot/foxy")
    # Another page and back: the choice is still here.
    open_page(page, "videos")
    open_page(page, "home/" + video)
    expect(maker.locator(".mc-option[aria-pressed=true]")).to_contain_text("Фоксі")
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
        assert db.execute("SELECT count(*) FROM studio_brand_settings s JOIN variants v USING (brand_id) WHERE v.id=? AND s.mascot='foxy'",
                          (video,)).fetchone() == (1,)
    print("Maker: text -> voice and host -> real video -> approval OK", flush=True)


def check_simple(page, root: Path) -> None:
    check_settings(page, root)
    check_studios(page)
    check_maker(page, root, "var_5")
