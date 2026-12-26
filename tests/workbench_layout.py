"""Every Workbench mode against the embedded, offline UI: content, language, theme and overflow."""

import re
from pathlib import Path

from playwright.sync_api import expect
from workbench_dom import assert_hygiene, assert_layout
from workbench_farm import BASE, database

# The System view names the schema the build migrated to: always the newest file.
LATEST_MIGRATION = max(p.name for p in (BASE / "migrations").glob("*.sql"))

MODES = {
    "home": [""],
    "canvas": [""],
    "videos": ["", "calendar"],
    "analytics": ["", "money", "health", "reply"],
    "system": ["", "checks", "maintenance", "logs"],
}
SCREENS = ((1440, 900), (1280, 800), (768, 1024), (390, 844))


def open_mode(page, mode: str, sub: str = "") -> None:
    # The logo leads to the maker: the expert menu keeps the schema in its place.
    page.locator(".logo" if mode == "home" else f"#nav a[data-view='{mode}']").click()
    page.locator(f"#view-{mode}:not([aria-busy]):visible").wait_for()
    if sub:
        page.locator(f"#view-{mode} .subnav a[href='#{mode}/{sub}']").click()
        page.locator(f"#view-{mode} .subnav a[href='#{mode}/{sub}'][aria-current='page']").wait_for()
        page.locator(f"#view-{mode}:not([aria-busy]):visible").wait_for()


def set_theme(page, theme: str) -> None:
    """The one button of the account menu names the theme it switches to."""
    page.locator("#account").click()
    button = page.locator("#account-menu #theme")
    expect(button).to_have_attribute("aria-label", "Світла тема" if theme == "light" else "Темна тема")
    button.click()
    page.keyboard.press("Escape")
    expect(page.locator("#account-menu")).to_be_hidden()
    assert page.evaluate("document.documentElement.dataset.theme") == theme


def set_brand(page, name: str) -> None:
    page.locator("#account").click()
    page.locator("#account-menu").get_by_role("radio", name=name, exact=True).click()
    expect(page.locator("#account-menu")).to_be_hidden()
    expect(page.locator("#side-brand strong")).to_have_text(name)


def check_side(page) -> None:
    """The rail keeps its width after a reload and every entry keeps a visible name in both widths."""
    root = page.locator("html")
    names = page.locator("#side-brand strong, #nav a:visible span, #side-queue span, #side-update span")
    for state, width in (("rail", 72), ("wide", 224)):
        page.locator("#side-toggle").click()
        expect(root).to_have_attribute("data-side", state)
        page.reload()
        page.locator(".node").first.wait_for()
        expect(root).to_have_attribute("data-side", state)
        expect(page.locator("#side-toggle")).to_have_attribute("aria-expanded", str(state == "wide").lower())
        assert page.locator("#side").evaluate("e => e.offsetWidth") == width
        expect(names).to_have_count(7)
        for name in names.all():
            expect(name).to_be_visible()
            assert name.evaluate("e => e.scrollWidth <= e.clientWidth + 1 || getComputedStyle(e).display === 'inline'"), name.inner_text()
        assert_layout(page, "side " + state)
    print("Side menu: both widths, names and reload OK", flush=True)


def check_home(page) -> None:
    """One question, one button. A ready topic fills the field and starts nothing by itself."""
    form = page.locator(".home-make")
    field = form.locator("#home-query")
    expect(form.get_by_role("button", name="Зробити відео")).to_be_enabled()
    topic = form.locator(".home-topic").first
    topic.click()
    expect(field).to_have_value(topic.inner_text().strip())
    expect(topic).to_have_attribute("aria-pressed", "true")
    field.fill("Інша тема")
    expect(topic).to_have_attribute("aria-pressed", "false")
    field.fill("")
    expect(page.locator(".home-video").first).to_be_visible()
    expect(page.locator(".home-list .line").first).to_be_visible()
    assert not page.evaluate("Boolean(FW.run?.running)"), "nothing may start without the button"
    print("Home: question, ready topics, videos and open issues OK", flush=True)


def check_theme_toggle(page) -> None:
    stored = "localStorage.getItem('fastcore.theme')"
    assert page.evaluate(stored) is None
    assert page.evaluate("document.documentElement.dataset.theme") == "dark"
    for theme in ("light", "dark"):
        set_theme(page, theme)
        assert page.evaluate(stored) == theme
        page.reload()
        page.locator(".node").first.wait_for()
        assert page.evaluate("document.documentElement.dataset.theme") == theme
    page.evaluate("() => {for (let i=0; i<3; i++) FW.toast('ADB · Вимкнено', 'warn')}")
    notice = page.locator("#toasts .toast")
    expect(notice).to_have_count(1)
    expect(notice.locator(".toast-count")).to_have_text("×3")
    notice.get_by_role("button", name="Закрити").click()
    expect(notice).to_have_count(0)
    check_side(page)
    print("Default dark, explicit light/dark reload and grouped notices OK", flush=True)


def check_modes(page, root: Path) -> None:
    """Hydrated content in both themes on desktops, a tablet and a phone."""
    checked = 0
    for mode, subs in MODES.items():
        for sub in subs:
            open_mode(page, mode, sub)
            label = f"{mode}/{sub}"
            if label == "system/checks":
                page.locator("#view-system .check-row").first.wait_for(timeout=70000)
                expect(page.locator("#view-system")).to_contain_text(LATEST_MIGRATION)
                expect(page.locator("#view-system .check-row").first).to_be_visible()
                expect(page.locator("#view-system .storage-bar")).to_be_visible()
                expect(page.locator("#view-system .core-tile")).to_have_count(4)
                expect(page.locator("#view-system .voice-matrix tbody tr")).to_have_count(7)
                expect(page.locator("#view-system .check-row[data-check^='tts:']")).to_have_count(0)
            if label == "videos/":
                expect(page.locator(".video-card video-frame.loaded img").first).to_be_visible()
            if label == "analytics/":
                page.locator(".trend-hit").last.hover()
                expect(page.locator(".trend-tip")).to_contain_text("230")
            assert_hygiene(page, root, label)
            for theme in ("light", "dark"):
                set_theme(page, theme)
                for w, h in SCREENS:
                    page.set_viewport_size({"width": w, "height": h})
                    assert_layout(page, f"{label} {theme}")
                    checked += 1
            page.set_viewport_size({"width": 1440, "height": 900})
    print(f"{checked} screens: light + dark, desktop, tablet and phone, no overflow", flush=True)


def check_drafts(page) -> None:
    """Background refreshes never wipe text the operator is typing."""
    open_mode(page, "analytics", "reply")
    field = page.locator("#view-analytics textarea[name=comment]")
    field.fill("Де це знято?")
    field.blur()
    page.evaluate("FW.backgroundRefresh()")
    expect(field).to_have_value("Де це знято?")
    field.fill("")


def check_calendar(page) -> None:
    open_mode(page, "videos", "calendar")
    expect(page.locator(".week-day")).to_have_count(7)
    expect(page.locator(".slot-card")).to_have_count(4)
    slot = page.locator(".slot-card").first
    expect(slot.locator("b")).to_have_text(re.compile(r"\d{2}:\d{2}"))
    expect(slot).to_contain_text("@field")
    expect(slot.locator("svg.youtube")).to_be_visible()
    slot.click()
    drawer = page.locator("dialog[open]")
    expect(drawer).to_contain_text("Опубліковано")
    drawer.get_by_role("button", name="Відкрити відео").click()
    expect(drawer.locator("video")).to_have_js_property("readyState", 4)
    page.keyboard.press("Escape")
    expect(drawer).to_be_hidden()
    page.get_by_role("button", name="Наступний тиждень").click()
    expect(page.locator(".slot-card")).to_have_count(0)
    page.get_by_role("button", name="Сьогодні").click()
    expect(page.locator(".slot-card")).to_have_count(4)
    print("Calendar OK", flush=True)


def check_money(page) -> None:
    open_mode(page, "analytics", "money")
    costs = page.locator("#economics")
    total = costs.locator(".stat", has_text="Прибуток").locator("strong")
    expect(total).to_have_text("—")
    dialog = page.locator("dialog[open]")
    costs.get_by_role("button", name="Витрати", exact=True).click()
    dialog.locator("input[name=proxy]").fill("1.50")
    dialog.locator("input[name=fixed]").fill("2")
    dialog.locator("button[type=submit]").click()
    expect(dialog).to_be_hidden()
    costs.get_by_role("button", name="Виплата", exact=True).click()
    dialog.locator("input[name=reference]").fill("sample")
    dialog.locator("input[name=amount]").fill("10")
    dialog.locator("button[type=submit]").click()
    expect(dialog).to_be_hidden()
    expect(total).to_contain_text("6,50")
    print("Monthly income, costs and profit OK", flush=True)


def check_observation(page) -> None:
    """One form records the Studio numbers and the clicks. The canvas total comes from the same data."""
    open_mode(page, "analytics")
    view = page.locator("#view-analytics")
    clicks = view.locator(".stat", has_text="Кліки").locator("strong")
    expect(clicks).to_have_text("12")
    view.get_by_role("button", name="Додати вимір").click()
    dialog = page.locator("dialog[open]")
    dialog.locator("input[name=clicks]").fill("27")
    dialog.locator("button[type=submit]").click()
    expect(dialog).to_be_hidden()
    expect(clicks).to_have_text("27")
    print("Manual observation OK", flush=True)


def check_ukrainian_brand(page, root: Path) -> None:
    open_mode(page, "canvas")
    page.locator("#add").click()
    page.locator("#add-menu").get_by_role("menuitem", name="Бренд", exact=True).click()
    dialog = page.locator("dialog[open]")
    dialog.locator("input[name=name]").fill("Київ у кадрі")
    dialog.locator("input[name=niche]").fill("Подорожі")
    dialog.locator("select[name=language]").select_option("uk-UA")
    expect(dialog.locator("input[name=slug]")).to_have_value("kyiv_u_kadri")
    expect(dialog.locator("details[open]")).to_have_count(1)  # the expert mode opens the rare fields
    dialog.locator("button[type=submit]").click()
    expect(dialog).to_be_hidden()
    set_brand(page, "Київ у кадрі")
    expect(page.locator("#brand-filter")).not_to_have_value("")
    expect(page.locator("[data-node^='topic:'], [data-node^='acc:'], [data-node^='dev:']")).to_have_count(0)
    expect(page.locator(".node.ghost")).to_have_count(2)
    set_brand(page, "Уся ферма")
    expect(page.locator("#brand-filter")).to_have_value("")
    expect(page.locator("[data-node^='topic:']")).to_have_count(1)
    with database(root) as db:
        row = db.execute("SELECT market_country, target_timezone FROM brands WHERE slug='kyiv_u_kadri'").fetchone()
    assert row == ("UA", "Europe/Kyiv")
    print("Brand filter and Ukrainian brand creation OK", flush=True)


def check_geo_controls(page, root: Path) -> None:
    """Run only against the disposable farm. Reopening must read the stored settings."""
    page.set_viewport_size({"width": 1280, "height": 800})
    studio = page.locator("dialog.node-studio[open]")
    analytics = page.locator('.node[data-node="analytics"]')
    analytics.dblclick()
    expect(studio.locator(".geo-region")).to_have_count(4)
    expect(studio.locator(".geo-pair")).to_have_count(8)
    studio.locator("[data-geo-mode=manual]").click()
    expect(studio.locator("[data-geo-mode=manual]")).to_have_attribute("aria-pressed", "true")
    region = studio.locator(".geo-region[data-region=FR]")
    region.locator("summary").click()
    region.locator("select[name=mode]").select_option("manual")
    region.locator("input[name=max_daily_posts]").fill("8")
    region.locator("[data-geo-save]").click()
    expect(region.locator("form")).to_be_hidden()
    with page.expect_response("**/api/allocator/preview") as res:
        studio.locator("[data-geo-preview]").click()
    assert res.value.status == 200 and res.value.json()["mode"] == "manual"
    expect(studio.locator(".geo-panel[inert]")).to_have_count(0)
    page.keyboard.press("Escape")
    expect(studio).to_be_hidden()
    channel = page.locator(".node.channel", has_text="@walks")
    channel.dblclick()
    quota = studio.locator(".geo-quota")
    slider = quota.locator("input[type=range]")
    slider.press("Home")
    slider.press("ArrowRight")
    slider.press("ArrowRight")
    quota.locator("[data-quota-mode=manual]").click()
    expect(quota.locator(".geo-lock[aria-pressed=true]")).to_have_count(2)
    with page.expect_response("**/allocation") as res:
        quota.locator('[data-format-sec="70"]').click()
    assert res.value.status == 200 and res.value.json()["lock_format_sec"] == 70
    page.keyboard.press("Escape")
    expect(studio).to_be_hidden()
    channel.dblclick()
    expect(slider).to_have_value("3")
    expect(quota.locator('[data-format-sec="70"]')).to_have_attribute("aria-pressed", "true")
    with database(root) as db:
        assert db.execute("SELECT count(*) FROM allocator_runs").fetchone() == (0,)
        assert db.execute("SELECT mode,max_daily_posts FROM region_policies WHERE region_code='FR'").fetchone() == ("manual", 8)
        assert db.execute(
            "SELECT allocation_mode,lock_daily_limit,lock_format_sec FROM platform_accounts WHERE handle='@walks'"
        ).fetchone() == ("manual", 3, 70)
    print("Regional preview and persistent channel locks OK", flush=True)
