"""Device tab checks shared with tests/workbench_smoke.py (kept <= 400 lines per file)."""

from __future__ import annotations

import base64
import re
import sqlite3
from contextlib import closing
from pathlib import Path

from playwright.sync_api import expect

_ONE_PIXEL_PNG = base64.b64decode(
    "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="
)

_FORBIDDEN_ENUMS = (
    "ACTION_REQUIRED",
    "REVIEW_BUFFER",
    "MUTATED",
    "TRIAGED",
    "SHADOWBAN_SUSPECTED",
    "NEEDS_LOGIN",
)


def assert_ui_hygiene(page, root: Path, label: str) -> None:
    """Verify zero raw DB enums, OS paths, or emoji in visible UI text."""
    visible = page.locator("body").inner_text()
    for token in _FORBIDDEN_ENUMS:
        assert not re.search(rf"\b{token}\b", visible), f"{label}: raw enum {token} visible"
    root_str = str(root)
    assert root_str not in visible and "C:\\SRX\\" not in visible and "C:/SRX/" not in visible, (
        f"{label}: raw OS path leaked into UI"
    )
    nav_text = page.locator("#nav").inner_text()
    assert not re.search(r"[\U0001F300-\U0001FAFF\u2600-\u27BF]", nav_text), (
        f"{label}: emoji found in navigation"
    )


def assert_responsive_viewports(page, label: str) -> None:
    """Verify 1440x900, 1280x800, 768x1024 (collapsed sidebar rail), and zero horizontal scroll."""
    for width, height in ((1440, 900), (1280, 800), (768, 1024)):
        page.set_viewport_size({"width": width, "height": height})
        ok = page.locator("html").evaluate("e => e.scrollWidth <= e.clientWidth")
        assert ok, f"{label}: horizontal overflow at {width}x{height}"
        if width == 768:
            box = page.locator("#sidebar").bounding_box()
            assert box and box["width"] <= 84, f"{label}: sidebar did not collapse at 768px ({box})"
    page.set_viewport_size({"width": 1280, "height": 800})


def open_section(page, tab: str, sub: str = "") -> None:
    page.locator(f"#nav a[data-tab='{tab}']").click()
    if sub:
        page.locator(f"#tab-{tab} .subnav a[href='#{tab}/{sub}']").click()


def check_theme_toggle(page) -> None:
    assert page.evaluate("document.documentElement.dataset.theme || 'light'") == "light"
    page.locator("#theme").click()
    assert page.evaluate("document.documentElement.dataset.theme") == "dark"
    assert page.evaluate("localStorage.getItem('fastcore.theme')") == "dark"
    page.reload()
    page.wait_for_selector("#health.ok, #health.warn, #health.bad", timeout=70000)
    assert page.evaluate("document.documentElement.dataset.theme") == "dark"
    assert page.evaluate("localStorage.getItem('fastcore.theme')") == "dark"
    page.locator("#theme").click()
    assert page.evaluate("document.documentElement.dataset.theme") == "light"
    assert page.evaluate("localStorage.getItem('fastcore.theme')") == "light"
    print("Light/Dark theme toggle & reload persistence OK", flush=True)


def check_sections_and_subviews(page, root: Path) -> None:
    for tab, selector in [
        ("dashboard", "#tab-dashboard .hero .btn.switch"),
        ("outbox", "#tab-outbox .subnav a"),
        ("topics", "#tab-topics .subnav a"),
        ("registry", "#tab-registry"),
        ("analytics", "#tab-analytics svg"),
        ("system", "#tab-system .subnav a"),
    ]:
        open_section(page, tab)
        page.wait_for_selector(selector)
        if tab == "system":
            expect(page.locator("#tab-system")).to_contain_text("0013_feeds.sql")
        assert_ui_hygiene(page, root, tab)
        assert_responsive_viewports(page, tab)
        page.set_viewport_size({"width": 390, "height": 844})
        assert page.locator("html").evaluate("e => e.scrollWidth <= e.clientWidth"), f"{tab} 390px"
        page.set_viewport_size({"width": 1280, "height": 800})
        print(tab, "OK", flush=True)

    for tab, sub, selector in [
        ("outbox", "calendar", "#publications-queue"),
        ("outbox", "pipeline", "#tab-outbox"),
        ("topics", "feeds", "#tab-topics"),
        ("topics", "channels", "#tab-topics"),
        ("analytics", "health", "#tab-analytics"),
        ("analytics", "reply", "#tab-analytics textarea"),
        ("system", "maintenance", "#tab-system"),
        ("system", "devices", "#tab-system"),
        ("system", "logs", "#tab-system .event-list"),
    ]:
        open_section(page, tab, sub)
        page.wait_for_selector(selector)
        assert_ui_hygiene(page, root, f"{tab}/{sub}")
        assert_responsive_viewports(page, f"{tab}/{sub}")


def check_policies(page, root: Path) -> None:
    """Selectors are saved immediately; a topic inherits until it has its own value."""

    def stored(table):
        with closing(sqlite3.connect(root / "data/factory.db")) as db:
            return db.execute(
                f"SELECT target_duration_preset,cta_rotation_mode,auto_approve_policy FROM {table}"
            ).fetchone()

    open_section(page, "dashboard")
    expect(page.locator("#tab-dashboard .hero")).to_contain_text("Тем на автопілоті — 0")
    open_section(page, "registry")
    brand = page.locator("#tab-registry .policy-bar select")
    expect(brand).to_have_count(3)
    assert [brand.nth(i).input_value() for i in range(3)] == ["short_40s", "ratio_80_20", "manual"]
    brand.nth(1).select_option("always")
    expect(page.locator(".toast", has_text=re.compile(r"збережено", re.IGNORECASE)).first).to_be_visible()
    assert stored("brands") == ("short_40s", "always", "manual")
    open_section(page, "topics")
    topic = page.locator("#tab-topics .policy-bar select")
    expect(topic.nth(1)).to_have_value("")
    expect(topic.nth(1).locator("option").first).to_contain_text("У кожному")
    topic.nth(0).select_option("rewards_70s")
    expect(page.locator(".toast", has_text=re.compile(r"збережено", re.IGNORECASE)).last).to_be_visible()
    expect(topic.nth(0)).to_be_enabled()
    assert stored("topics") == ("rewards_70s", None, None)
    topic.nth(0).select_option("")
    expect(topic.nth(0)).to_be_enabled()
    expect(topic.nth(0)).to_have_value("")
    assert stored("topics") == (None, None, None)
    print("Policy selectors and Zero-Touch OK", flush=True)


def check_badges(page) -> None:
    open_section(page, "outbox")
    gallery = page.locator("#tab-outbox")
    expect(gallery.locator("[data-badge='cta']")).to_have_attribute(
        "title", "https://example.com/?utm_content=var_0"
    )
    expect(gallery.locator("[data-badge='qc-fail']")).to_have_attribute("title", "Звук занадто тихий")
    expect(gallery.locator("[data-badge='qc-pass']")).to_have_count(1)
    expect(gallery.locator("[data-badge='organic']")).to_have_count(5)
    print("QC and CTA badges OK", flush=True)


def replace_first_shot(drawer, shot_id: str) -> None:
    drawer.locator("button", has_text=re.compile(r"Замінити кадр", re.IGNORECASE)).first.click()
    picker = drawer.page.locator("dialog.drawer[open]").last
    choice = picker.locator(f"button.shot-choice:has(img[src*='/media/shot/{shot_id}/thumb'])").first
    choice.click()


def seed_devices(root: Path, ts: str) -> str:
    shot_dir = root / "logs" / "devices"
    shot_dir.mkdir(parents=True, exist_ok=True)
    shot = shot_dir / "pix_smoke.png"
    shot.write_bytes(_ONE_PIXEL_PNG)
    dev_id = "dev_smoke01"
    with closing(sqlite3.connect(root / "data/factory.db")) as db, db:
        db.execute(
            "INSERT INTO android_devices(id,serial,label,model,android_version,geo_tag,status,"
            "battery_pct,temperature_c,last_seen_at,last_screenshot,created_at,updated_at) "
            "VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)",
            (dev_id, "PIXSMOKE1", "Pixel-US-1", "Pixel_7", "14", "US-NY", "ONLINE", 82, 34.5, ts, str(shot), ts, ts),
        )
    return dev_id


def check_devices_tab(page, root: Path) -> None:
    page.locator("#nav a[data-tab='system']").click()
    page.locator("#tab-system .subnav a[href='#system/devices']").click()
    sec = page.locator("#tab-system")
    expect(sec).to_contain_text("Pixel-US-1")
    expect(sec).to_contain_text("82%")
    assert_ui_hygiene(page, root, "system/devices")

    sec.locator("button", has_text="Скріншот").first.click()
    drawer = page.locator("dialog.drawer[open]")
    expect(drawer).to_be_visible()
    expect(drawer.locator("img[src*='/media/devices/dev_smoke01']")).to_be_visible()
    drawer.locator("button[aria-label='Закрити']").click()
    expect(drawer).to_be_hidden()

    screen_btn = sec.locator("button", has_text=re.compile(r"Екран")).first
    if screen_btn.is_disabled():
        assert "scrcpy" in (screen_btn.get_attribute("title") or "").lower()

    sec.locator("button", has_text="Редагувати").first.click()
    drawer = page.locator("dialog.drawer[open]")
    expect(drawer).to_be_visible()
    drawer.locator("input[name=label]").fill("Pixel-Calibrated")
    drawer.locator("button[type=submit], .drawer-footer button.primary").first.click()
    expect(drawer).to_be_hidden()
    expect(page.locator(".toast", has_text=re.compile(r"збережено", re.IGNORECASE)).last).to_be_visible()
    expect(sec).to_contain_text("Pixel-Calibrated")
    with closing(sqlite3.connect(root / "data/factory.db")) as db:
        assert db.execute("SELECT label FROM android_devices WHERE id='dev_smoke01'").fetchone() == (
            "Pixel-Calibrated",
        )

    # Verify Brands & Accounts offers adb_android via Publisher Drawer and saves device binding
    with page.expect_response(lambda r: r.url.endswith("/api/accounts") and r.request.method == "GET"):
        page.locator("#nav a[data-tab='registry']").click()
    reg = page.locator("#tab-registry")
    expect(reg).to_contain_text("@field")
    reg.locator("button", has_text=re.compile(r"Налаштувати публікацію|Публікація|Редагувати", re.IGNORECASE)).first.click()
    drawer = page.locator("dialog.drawer[open]")
    expect(drawer).to_be_visible()
    for summary in drawer.locator("details:not([open]) summary").all():
        summary.click()
    drawer.locator("select[name=publish_mode]").select_option("adb_android")
    dev_sel = drawer.locator("select[name=device_id]")
    expect(dev_sel).to_be_enabled()
    dev_sel.select_option("dev_smoke01")
    drawer.locator("button[type=submit], .drawer-footer button.primary").first.click()
    expect(drawer).to_be_hidden()
    expect(reg).to_contain_text("Смартфон Android")
    with closing(sqlite3.connect(root / "data/factory.db")) as db:
        assert db.execute(
            "SELECT a.adb_serial, b.device_id FROM platform_accounts a "
            "JOIN account_device_bindings b ON b.account_id = a.id WHERE a.handle='@field'"
        ).fetchone() == ("PIXSMOKE1", "dev_smoke01")
    print("Devices sub-view and adb_android binding OK", flush=True)
