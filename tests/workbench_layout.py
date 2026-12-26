"""Every Workbench mode against the embedded, offline UI: content, language, theme and overflow."""

import re
from pathlib import Path

from playwright.sync_api import expect
from workbench_dom import assert_hygiene, assert_layout
from workbench_farm import BASE, database

# The System view names the schema the build migrated to: always the newest file.
LATEST_MIGRATION = max(p.name for p in (BASE / "migrations").glob("*.sql"))

MODES = {
    "canvas": [""],
    "videos": ["", "calendar"],
    "analytics": ["", "money", "health", "reply"],
    "system": ["", "integrations", "components", "storage", "logs", "build"],
}
SCREENS = ((1440, 900), (1280, 800), (768, 1024), (390, 844))


def open_mode(page, mode: str, sub: str = "") -> None:
    page.locator(f"#nav a[data-view='{mode}']").click()
    page.locator(f"#view-{mode}:not([aria-busy]):visible").wait_for()
    if sub:
        page.locator(f"#view-{mode} .subnav a[href='#{mode}/{sub}']").click()
        page.locator(
            f"#view-{mode} .subnav a[href='#{mode}/{sub}'][aria-current='page']"
        ).wait_for()
        page.locator(f"#view-{mode}:not([aria-busy]):visible").wait_for()


def set_theme(page, theme: str) -> None:
    """One press switches at once. The button shows and names the theme it leads to."""
    button = page.locator("#theme")
    for now in ("light", "dark") if theme == "dark" else ("dark", "light"):
        name = "Темна тема" if now == "light" else "Світла тема"
        expect(button).to_have_attribute("title", name)
        expect(button).to_have_attribute("aria-label", name)
        if now != theme:
            button.click()
    assert page.evaluate("document.documentElement.dataset.theme") == theme


def set_brand(page, name: str) -> None:
    page.locator("#side-brand button").click()
    page.locator("#brand-menu").get_by_role(
        "menuitemradio", name=name, exact=True
    ).click()
    expect(page.locator("#brand-menu")).to_be_hidden()
    expect(page.locator("#side-brand strong")).to_have_text(name)


def check_side(page) -> None:
    """The rail keeps its width after a reload and every entry keeps a visible name in both widths."""
    root = page.locator("html")
    names = page.locator(
        "#side-brand strong, #nav a:visible span, #side-queue span, #side-update span"
    )
    for state, width in (("rail", 72), ("wide", 224)):
        page.locator("#side-toggle").click()
        expect(root).to_have_attribute("data-side", state)
        page.reload()
        page.locator(".node").first.wait_for()
        expect(root).to_have_attribute("data-side", state)
        expect(page.locator("#side-toggle")).to_have_attribute(
            "aria-expanded", str(state == "wide").lower()
        )
        assert page.locator("#side").evaluate("e => e.offsetWidth") == width
        expect(names).to_have_count(7)
        for name in names.all():
            expect(name).to_be_visible()
            assert name.evaluate(
                "e => e.scrollWidth <= e.clientWidth + 1 || getComputedStyle(e).display === 'inline'"
            ), name.inner_text()
        assert_layout(page, "side " + state)
    print("Side menu: both widths, names and reload OK", flush=True)


def check_frame(page) -> None:
    """The side card holds only the brands, the bar only the theme button: no menu of the look is left."""
    brands, card = page.locator("#brand-menu"), page.locator("#side-brand button")
    card.click()
    expect(brands).to_be_visible()
    expect(brands.get_by_role("menuitemradio", checked=True)).to_be_focused()
    # The whole farm has no settings of its own: they belong to a brand.
    expect(page.locator("#brand-new")).to_have_text("Новий бренд")
    expect(page.locator("#brand-settings")).to_be_hidden()
    expect(brands.get_by_role("switch")).to_have_count(0)
    page.keyboard.press("End")
    expect(page.locator("#brand-new")).to_be_focused()
    page.keyboard.press("Escape")
    expect(brands).to_be_hidden()
    expect(card).to_be_focused()
    expect(page.locator("#account, #account-menu, #expert, #hotkeys")).to_have_count(0)
    expect(page.locator("#bar-end > :last-child")).to_have_id("theme")
    expect(page.locator("#theme")).not_to_have_attribute(
        "aria-haspopup", re.compile(".*")
    )
    # The shortcuts keep their key and their line in the palette.
    page.locator("#main").focus()
    page.keyboard.press("?")
    expect(page.locator("dialog.keys[open]")).to_be_visible()
    page.keyboard.press("Escape")
    for name, route in (
        ("Модель тексту", "#system/integrations/models"),
        ("Проксі", "#system/storage/singbox"),
    ):
        page.locator("#vitals").get_by_role("button", name=name).click()
        assert page.evaluate("location.hash") == route
    page.locator("#side-update").click()
    assert page.evaluate("location.hash") == "#system/build"
    open_mode(page, "canvas")
    print("Brand menu, theme button, shortcuts sheet and system links OK", flush=True)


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
    check_frame(page)
    print("Default dark, explicit light/dark reload and grouped notices OK", flush=True)


def check_system_tab(page, tab: str) -> None:
    """Every part of «Система» lives in one tab only."""
    view = page.locator("#view-system")
    expect(view.locator(".core-tile")).to_have_count(4 if tab == "" else 0)
    expect(view.locator("[data-key=disk]")).to_have_count(1 if tab == "storage" else 0)
    expect(view.locator(".btn.primary")).to_have_count(
        1 if tab in {"", "storage", "build"} else 0
    )
    if tab == "":
        view.locator(".sys-health:not([data-state=busy])").wait_for(timeout=70000)
        expect(view.locator(".sys-health")).to_contain_text(
            re.compile(r"\d+ з \d+ готові")
        )
        assert (
            view.locator("[data-fix]").count()
            == view.locator(".sys-issues .line").count()
        )
    if tab == "integrations":
        expect(view.locator(".sys-group")).to_have_count(3)
        expect(view.locator(".check-card")).to_have_count(10)
    if tab == "components":
        expect(view.locator(".check-card[data-status='']")).to_have_count(
            0, timeout=70000
        )
        expect(view.locator(".voice-matrix tbody tr")).to_have_count(7)
        expect(view.locator(".check-card[data-check^='tts:']")).to_have_count(0)
    if tab == "storage":
        expect(view.locator(".storage-bar")).to_be_visible()
        expect(view.get_by_role("switch")).to_have_count(2)
        expect(view.locator(".check-card")).to_have_count(2)
    if tab == "build":
        expect(view).to_contain_text(LATEST_MIGRATION)


def check_system_links(page) -> None:
    """A link opens the tab, focuses and outlines one card. Later data neither repeats that nor closes a form."""
    view = page.locator("#view-system")
    links = (
        ("integrations", "stocks:pexels", "stocks:pexels"),
        ("integrations", "PEXELS", "stocks:pexels"),
        ("integrations", "models", "models"),
        ("components", "adb", "adb"),
        ("components", "tts:local:uk-UA", "tts:local:uk-UA"),
        ("storage", "singbox", "singbox"),
        ("storage", "backup:restic", "backup:restic"),
        ("storage", "disk", "disk"),
    )
    for tab, key, found in links:
        page.evaluate("([tab, key]) => FW.openSystemTab(tab, key)", [tab, key])
        lit = view.locator(".is-lit")
        expect(lit).to_have_attribute("data-key", found)
        expect(lit).to_be_in_viewport()
        assert lit.evaluate("e => e.contains(document.activeElement)"), key
        expect(lit).to_have_count(0, timeout=4000)
    # The same link again, then a result that arrives later.
    page.evaluate("FW.openSystemTab('storage', 'disk')")
    expect(view.locator("[data-key=disk].is-lit")).to_be_visible()
    expect(view.locator(".is-lit")).to_have_count(0, timeout=4000)
    page.evaluate("FW.emit('health')")
    expect(view.locator(".is-lit")).to_have_count(0)
    # The first check of the program takes seconds: the card is on the page before it ends.
    page.evaluate(
        "() => { FW.data.doctor = null; FW.openSystemTab('integrations', 'stocks:pixabay'); }"
    )
    card = view.locator("[data-key='stocks:pixabay']")
    expect(card).to_have_class(re.compile("is-lit"))
    expect(card).to_contain_text("Перевіряємо")
    card.get_by_role("button").first.click()
    field = page.locator("dialog[open] input[name=PIXABAY_API_KEY]")
    field.fill("draft")
    expect(card).not_to_contain_text("Перевіряємо", timeout=70000)
    expect(field).to_have_value("draft")
    page.keyboard.press("Escape")
    # Every result of the core has a card or a voice mark in its own tab.
    names = page.evaluate(
        "FW.data.doctor.checks.map(c => [FW.sys.home(c.name), c.name])"
    )
    for tab in ("integrations", "components", "storage"):
        page.evaluate("tab => FW.openSystemTab(tab)", tab)
        page.locator("#view-system:not([aria-busy]) .system-page").wait_for()
        shown = view.locator("[data-check]").evaluate_all(
            "list => list.map(e => e.dataset.check)"
        )
        assert not {name for home, name in names if home == tab} - set(shown), tab
    print("System: six tabs, links to cards and no lost check OK", flush=True)


def check_modes(page, root: Path) -> None:
    """Hydrated content in both themes on desktops, a tablet and a phone."""
    checked = 0
    for mode, subs in MODES.items():
        for sub in subs:
            open_mode(page, mode, sub)
            label = f"{mode}/{sub}"
            if mode == "system":
                check_system_tab(page, sub)
            if label == "videos/":
                expect(
                    page.locator(".video-card video-frame.loaded img").first
                ).to_be_visible()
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
    print(
        f"{checked} screens: light + dark, desktop, tablet and phone, no overflow",
        flush=True,
    )
    check_system_links(page)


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
    page.locator("#side-brand button").click()
    page.locator("#brand-new").click()
    dialog = page.locator("dialog[open]")
    dialog.locator("input[name=name]").fill("Київ у кадрі")
    dialog.locator("input[name=niche]").fill("Подорожі")
    # The core makes the code. A ready market needs no fields of its own, «Інша» follows the language.
    expect(dialog.locator("input[name=slug]")).to_have_count(0)
    dialog.locator(".brand-geo").get_by_text("DE", exact=True).click()
    expect(dialog.locator("select[name=language]")).to_have_value("de-DE")
    expect(dialog.locator(".brand-market")).to_have_text(
        "Німецька · Німеччина · Europe/Berlin"
    )
    expect(dialog.get_by_label("Код країни")).to_have_count(0)
    dialog.locator(".brand-geo").get_by_text("Інша", exact=True).click()
    dialog.locator("select[name=language]").select_option("uk-UA")
    expect(dialog.get_by_label("Код країни")).to_have_value("UA")
    expect(dialog.get_by_label("Часовий пояс")).to_have_value("Europe/Kyiv")
    expect(dialog.locator("details[open]")).to_have_count(1)
    dialog.locator("button[type=submit]").click()
    expect(dialog).to_be_hidden()
    set_brand(page, "Київ у кадрі")
    expect(page.locator("#brand-filter")).not_to_have_value("")
    expect(
        page.locator("[data-node^='topic:'], [data-node^='acc:'], [data-node^='dev:']")
    ).to_have_count(0)
    expect(page.locator(".node.ghost")).to_have_count(2)
    set_brand(page, "Уся ферма")
    expect(page.locator("#brand-filter")).to_have_value("")
    expect(page.locator("[data-node^='topic:']")).to_have_count(1)
    with database(root) as db:
        row = db.execute(
            "SELECT market_country, target_timezone FROM brands WHERE slug='kyiv_u_kadri'"
        ).fetchone()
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
    expect(studio.locator("[data-geo-mode=manual]")).to_have_attribute(
        "aria-pressed", "true"
    )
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
    expect(quota.locator('[data-format-sec="70"]')).to_have_attribute(
        "aria-pressed", "true"
    )
    with database(root) as db:
        assert db.execute("SELECT count(*) FROM allocator_runs").fetchone() == (0,)
        assert db.execute(
            "SELECT mode,max_daily_posts FROM region_policies WHERE region_code='FR'"
        ).fetchone() == ("manual", 8)
        assert db.execute(
            "SELECT allocation_mode,lock_daily_limit,lock_format_sec FROM platform_accounts WHERE handle='@walks'"
        ).fetchone() == ("manual", 3, 70)
    print("Regional preview and persistent channel locks OK", flush=True)
