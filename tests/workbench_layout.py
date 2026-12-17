"""Layout, language and theme checks of every Workbench mode against the embedded, offline UI."""

import re
import sqlite3
from contextlib import closing
from pathlib import Path

from playwright.sync_api import expect

MODES = {
    "canvas": [""],
    "videos": ["", "calendar"],
    "analytics": ["", "money", "health", "reply"],
    "system": ["", "maintenance", "queue", "logs"],
}
DESKTOPS = ((1440, 900), (1280, 800))
FORBIDDEN = re.compile(
    r"\b(ACTION_REQUIRED|REVIEW_BUFFER|MUTATED|TRIAGED|SHADOWBAN_SUSPECTED|NEEDS_LOGIN|EXPORTED|"
    r"COOLDOWN|PUBLISHED|PENDING|READY|SCHEDULED|ratio_80_20|short_40s|rewards_70s)\b|"
    r"\b(?:var|pub|src|job|dev|clip|acc|br|brand|topic|shot)_[a-z0-9_-]+|[A-Za-z]:[\\/]SRX[\\/]"
)
EMOJI = re.compile(r"[\U0001F300-\U0001FAFF☀-➿]")


def assert_ui_hygiene(page, root: Path, label: str) -> None:
    text = page.locator("body").inner_text()
    match = FORBIDDEN.search(text)
    assert not match, (label, match.group())
    assert str(root) not in text, f"{label}: raw OS path leaked into UI"
    controls = page.locator("#nav, h1, h2, h3, button").all_inner_texts()
    assert not EMOJI.search(" ".join(controls)), f"{label}: unexpected emoji"
    assert "Не вдалося завантажити" not in text, label
    assert not re.search(r"\b(?:null|undefined|NaN|false|true)\b", text), label


def assert_layout(page, label: str) -> None:
    oversize = page.locator(
        "html, main, .page:visible, .drawer[open], .drawer[open] .drawer-body, .card:visible, "
        ".inspector-scroll:visible, .event-list:visible"
    ).evaluate_all("""items => items.filter(e => e.scrollWidth > e.clientWidth + 1)
        .map(e => [e.id || e.className, e.scrollWidth, e.clientWidth])""")
    assert not oversize, (label, page.viewport_size, "horizontal overflow", oversize)
    assert not page.locator(".view:visible .skeleton").count(), (label, "still loading")
    bar = page.locator("#toolbar").bounding_box()
    assert bar and bar["height"] == 56, (label, bar)


def open_mode(page, mode: str, sub: str = "") -> None:
    page.locator(f"#nav a[data-view='{mode}']").click()
    page.locator(f"#view-{mode}:not([aria-busy]):visible").wait_for()
    if sub:
        page.locator(f"#view-{mode} .subnav a[href='#{mode}/{sub}']").click()
        page.locator(f"#view-{mode} .subnav a[href='#{mode}/{sub}'][aria-current='page']").wait_for()
        page.locator(f"#view-{mode}:not([aria-busy]):visible").wait_for()


def check_theme_toggle(page) -> None:
    stored = "localStorage.getItem('fastcore.theme')"
    for theme in ("dark", "light"):
        page.locator("#theme").click()
        assert page.evaluate("document.documentElement.dataset.theme") == theme
        assert page.evaluate(stored) == theme
        page.reload()
        page.locator(".node").first.wait_for()
        assert page.evaluate("document.documentElement.dataset.theme || 'light'") == theme
    print("Light/Dark toggle and reload OK", flush=True)


def check_modes(page, root: Path) -> None:
    """Hydrated content in both themes at both requested sizes, plus a tablet and a phone."""
    checked = 0
    for mode, subs in MODES.items():
        for sub in subs:
            open_mode(page, mode, sub)
            label = f"{mode}/{sub}"
            if label == "system/":
                expect(page.locator("#view-system")).to_contain_text("0013_feeds.sql")
                expect(page.locator("#view-system .check-list").first).to_be_visible()
            if label == "videos/":
                expect(page.locator(".video-card video-frame.loaded img").first).to_be_visible()
            if label == "analytics/":
                page.locator(".trend-hit").last.hover()
                expect(page.locator(".trend-tip")).to_contain_text("230")
            assert_ui_hygiene(page, root, label)
            for theme in ("light", "dark"):
                if theme == "dark":
                    page.locator("#theme").click()
                for w, h in DESKTOPS:
                    page.set_viewport_size({"width": w, "height": h})
                    assert_layout(page, label + theme)
                    checked += 1
            page.locator("#theme").click()
            for w, h in ((768, 1024), (390, 844)):
                page.set_viewport_size({"width": w, "height": h})
                assert_layout(page, label)
            page.set_viewport_size({"width": 1440, "height": 900})
        print(mode, "OK", flush=True)
    print(f"{checked} desktop screens (light + dark), tablet and phone: no overflow", flush=True)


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
    expect(slot).to_contain_text("Field Notes")
    expect(slot.locator(".slot-time b")).to_have_text(re.compile(r"\d{2}:\d{2}"))
    expect(slot.locator("svg.youtube")).to_be_visible()
    slot.click()
    drawer = page.locator("dialog[open]")
    expect(drawer).to_contain_text("Вихід за розкладом")
    drawer.get_by_text("Відкрити студію", exact=True).click()
    expect(drawer.locator("video")).to_have_js_property("readyState", 4)
    expect(drawer).to_contain_text("Опубліковано")
    page.keyboard.press("Escape")
    expect(drawer).to_be_hidden()
    page.locator("#publications-queue").get_by_text("Вирішити", exact=True).first.click()
    for label in ("Підтвердити вручну (URL)", "Дозволити повтор", "Скасувати слот"):
        expect(drawer.get_by_text(label, exact=True)).to_be_visible()
    page.keyboard.press("Escape")
    page.get_by_role("button", name="Наступні 7 днів").click()
    expect(page.locator("#view-videos")).to_contain_text("У ці 7 днів слотів немає")


def check_money(page) -> None:
    open_mode(page, "analytics", "money")
    costs = page.locator("#economics")
    expect(costs).to_contain_text("Не підтверджено")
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
    expect(costs.locator(".econ-summary").first).to_contain_text("6,50")
    open_mode(page, "canvas")
    expect(page.locator("[data-node='analytics']")).to_contain_text("6,50")
    print("Monthly income, costs and profit OK", flush=True)


def check_ukrainian_brand(page, root: Path) -> None:
    open_mode(page, "canvas")
    page.locator("#add").click()
    page.locator("#add-menu [role=menuitem]", has_text="Новий бренд").click()
    dialog = page.locator("dialog[open]")
    dialog.locator("input[name=name]").fill("Київ у кадрі")
    dialog.locator("input[name=niche]").fill("Подорожі")
    dialog.locator("select[name=language]").select_option("uk-UA")
    expect(dialog.locator("input[name=slug]")).to_have_value("kyiv_u_kadri")
    expect(dialog.locator("details[open]")).to_have_count(0)
    dialog.locator("button[type=submit]").click()
    expect(dialog).to_be_hidden()
    page.locator("#brand-filter").select_option(label="Київ у кадрі")
    expect(page.locator("[data-node^='topic:'], [data-node^='acc:'], [data-node^='dev:']")).to_have_count(0)
    expect(page.locator(".node.ghost")).to_have_count(2)
    page.locator("#brand-filter").select_option("")
    expect(page.locator("[data-node^='topic:']")).to_have_count(1)
    with closing(sqlite3.connect(root / "data/factory.db")) as db:
        assert db.execute("SELECT market_country, target_timezone FROM brands WHERE slug='kyiv_u_kadri'").fetchone() == (
            "UA",
            "Europe/Kyiv",
        )
    print("Brand filter and Ukrainian brand creation OK", flush=True)
