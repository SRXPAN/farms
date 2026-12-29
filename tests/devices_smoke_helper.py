"""Phones, channels, donors and rules for tests/workbench_smoke.py (kept <= 400 lines per file)."""

from __future__ import annotations

import base64
import re
from pathlib import Path

from playwright.sync_api import expect
from workbench_canvas import node, open_node
from workbench_dom import assert_hygiene
from workbench_farm import database
from workbench_layout import open_mode

_ONE_PIXEL_PNG = base64.b64decode(
    "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="
)


def choose_brand(page, name: str) -> None:
    """The brand on screen is picked in the menu of the side card, as the operator does it."""
    page.locator("#side-brand button").click()
    page.locator("#brand-menu [role=menuitemradio]", has_text=name).click()
    expect(page.locator("#brand-menu")).to_be_hidden()


def check_policies(page, root: Path) -> None:
    """Selectors are saved immediately; a topic inherits until it has its own value."""

    def stored(table):
        with database(root) as db:
            return db.execute(
                f"SELECT target_duration_preset,cta_rotation_mode,auto_approve_policy FROM {table}"
            ).fetchone()

    open_mode(page, "canvas")
    choose_brand(page, "Field Notes")
    page.locator("#side-brand button").click()
    page.locator("#brand-settings").click()
    expect(page.locator("#brand-menu")).to_be_hidden()
    panel = page.locator("#inspector")
    expect(panel.locator("h2")).to_have_text("Field Notes")
    brand = panel.locator(".inspector-body select")
    expect(brand).to_have_count(3)
    assert [brand.nth(i).input_value() for i in range(3)] == ["short_40s", "ratio_80_20", "manual"]
    with page.expect_response(lambda r: r.request.method == "PUT" and r.url.endswith("/policy")) as reply:
        brand.nth(1).select_option("always")
    assert reply.value.ok
    assert stored("brands") == ("short_40s", "always", "manual")
    choose_brand(page, "Уся ферма")
    panel = open_node(page, page.locator(".node.topic").get_attribute("data-node"))
    expect(panel.locator(".topic-sub-actions")).not_to_contain_text("Скаутити")
    expect(panel.get_by_role("button", name="Шукати кадри")).to_be_visible()
    expect(panel.get_by_role("button", name="Чернетка сценарію")).to_be_visible()
    expect(panel.get_by_role("button", name="Редагувати назву")).to_be_visible()
    expect(panel.get_by_role("button", name="Видалити тему")).to_be_visible()
    quick = panel.locator(".policy-quick select")
    for value in ("rewards_70s", ""):
        with page.expect_response(lambda r: r.request.method == "PUT" and r.url.endswith("/policy")) as reply:
            quick.select_option(value)
        assert reply.value.ok
        expect(quick).to_be_enabled()
        expect(quick).to_have_value(value)
        assert stored("topics") == (value or None, None, None)
    queries = panel.locator("textarea[name=search_queries]")
    brief = panel.locator("textarea[name=angle_brief]")
    queries.fill("Field notes 4K walk, quiet city rain")
    brief.fill("Факти про архітектуру без клікбейту")
    with page.expect_response(lambda r: r.request.method == "PATCH" and "/api/topics/" in r.url) as reply:
        brief.blur()
    assert reply.value.ok
    switch = panel.get_by_role("switch", name="Автопілот теми")
    with page.expect_response(lambda r: r.request.method == "PUT" and r.url.endswith("/autopilot")) as reply:
        switch.click()
    assert reply.value.ok
    expect(switch).to_have_attribute("aria-checked", "true")
    expect(panel.locator(".topic-auto-grid")).to_be_visible()
    for _ in range(2):
        with page.expect_response(lambda r: r.request.method == "PUT" and r.url.endswith("/autopilot")) as reply:
            panel.get_by_role("button", name="Збільшити: відео на день").click()
        assert reply.value.ok
    with database(root) as db:
        row = db.execute("SELECT posts_per_day, autopilot_enabled, search_modifiers, angle_brief FROM topics").fetchone()
        assert row[0] == 3 and row[1] == 1 and "quiet city rain" in row[2] and "архітектуру" in row[3], row
    expect(page.locator(".node.topic")).to_contain_text("3/день")
    expect(panel.locator(".inspector-head")).to_contain_text("Пауза")
    print("Brand rules, topic brief, topic inspector and topic autopilot OK", flush=True)


def check_badges(page) -> None:
    """The gallery marks only what differs: an offer link and a failed check."""
    open_mode(page, "videos")
    gallery = page.locator("#view-videos")
    expect(gallery.locator(".video-card")).to_have_count(6)
    expect(gallery.locator("[data-mark='cta']")).to_have_count(1)
    expect(gallery.locator(".badge", has_text="Брак")).to_have_attribute("title", "Звук занадто тихий")
    print("QC and CTA marks OK", flush=True)


def check_donor_channel(page) -> None:
    """«Створити» holds the four things without a card of their own on the schema. A donor comes from its studio, the inspector pauses and removes it."""
    open_mode(page, "canvas")
    page.locator("#add").click()
    names = [t.strip() for t in page.locator("#add-menu [role=menuitem]").all_inner_texts()]
    assert names == ["Відео", "Відео з мого тексту", "Канал", "Офер", "Проксі"], names
    page.keyboard.press("Escape")
    # The whole farm is on the screen, so the cards are small: a double click opens the studio at any scale.
    page.locator(".node[data-node='import'] .node-text").dblclick(delay=45)
    page.locator("dialog.node-studio[open]").get_by_role("button", name="Додати донора").click()
    dialog = page.locator("dialog.drawer[open]:not(.node-studio)")
    dialog.locator("input[name=url]").fill("https://youtube.com/@sample")
    dialog.locator("button[type=submit]").click()
    expect(dialog).to_be_hidden()
    page.keyboard.press("Escape")
    expect(page.locator("dialog.node-studio[open]")).to_have_count(0)
    card = page.locator(".node.donor")
    expect(card).to_contain_text("@sample")
    card.locator("strong").click()
    key = card.get_attribute("data-node")
    wire = page.locator(f"g[data-wire='{key}>import'] .wire-base")
    assert wire.evaluate("p => p.getTotalLength()") > 12
    panel = page.locator("#inspector")
    expect(panel).to_contain_text("@sample")
    panel.get_by_role("button", name="Пауза").click()
    expect(panel.locator(".inspector-head")).to_contain_text("Пауза")
    panel.get_by_role("button", name="Увімкнути").click()
    expect(panel.locator(".inspector-head")).to_contain_text("Активний")
    panel.get_by_role("button", name="Видалити").click()
    page.locator("dialog.drawer.confirm[open] button.danger").click()
    expect(card).to_have_count(0)
    expect(panel).to_be_hidden()
    print("Menu of four, donor from the studio, pause and delete OK", flush=True)


def replace_first_shot(drawer, shot_id: str) -> None:
    drawer.locator("button", has_text=re.compile(r"Замінити кадр", re.IGNORECASE)).first.click()
    picker = drawer.page.locator("dialog.drawer[open]").last
    expect(picker.locator(".shot-choice.used:disabled")).to_have_count(5)
    frame = picker.locator("video-frame")
    frame.scroll_into_view_if_needed()
    expect(frame.locator("img")).to_be_visible()
    choice = picker.locator(f"button.shot-choice:has(img[src*='/media/shot/{shot_id}/thumb'])").first
    choice.click()


def seed_devices(root: Path, ts: str) -> str:
    shot_dir = root / "logs" / "devices"
    shot_dir.mkdir(parents=True, exist_ok=True)
    shot = shot_dir / "pix_smoke.png"
    shot.write_bytes(_ONE_PIXEL_PNG)
    dev_id = "dev_smoke01"
    with database(root) as db:
        db.execute(
            "INSERT INTO android_devices(id,serial,label,model,android_version,geo_tag,status,"
            "battery_pct,temperature_c,last_seen_at,last_screenshot,created_at,updated_at) "
            "VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)",
            (dev_id, "PIXSMOKE1", "Pixel-US-1", "Pixel_7", "14", "US-NY", "ONLINE", 82, 34.5, ts, str(shot), ts, ts),
        )
    return dev_id


def check_phone(page, root: Path) -> None:
    card = node(page, "dev:dev_smoke01")
    expect(card).to_have_class(re.compile("phone"))
    for text in ("Pixel-US-1", "82%", "Онлайн"):
        expect(card).to_contain_text(text)
    expect(card.locator("svg.phone-glyph.ok")).to_be_visible()
    panel = open_node(page, "dev:dev_smoke01")
    for text in ("82%", "34.5 °C", "Екран"):
        expect(panel).to_contain_text(text)
    expect(panel.locator("img[src*='/media/devices/dev_smoke01']")).to_be_visible()
    for name in ("Екран", "UI Dump", "Сканувати"):
        button = panel.get_by_role("button", name=name)
        expect(button).to_be_visible()
        assert button.is_enabled() or button.get_attribute("title"), name
    assert_hygiene(page, root, "phone")
    panel.get_by_role("button", name="Змінити").click()
    dialog = page.locator("dialog.drawer[open]")
    dialog.locator("input[name=label]").fill("Pixel-Calibrated")
    dialog.locator("button[type=submit]").click()
    expect(dialog).to_be_hidden()
    expect(card).to_contain_text("Pixel-Calibrated")
    expect(panel.locator("h2")).to_have_text("Pixel-Calibrated")

    # Binding a channel moves it from the manual outbox to the phone.
    panel = open_node(page, "outbox")
    panel.locator(".line", has_text="@field").get_by_role("button", name="Відкрити").click()
    expect(panel.locator("h2")).to_have_text("@field")
    panel.locator(".inspector-actions").get_by_role("button", name="Змінити").click()
    expect(dialog.locator("input[name=app_package]")).to_be_disabled()
    dialog.locator("select[name=publish_mode]").select_option("adb_android")
    dialog.locator("select[name=device_id]").select_option("dev_smoke01")
    dialog.locator("input[name=max_posts_per_day]").fill("4")
    dialog.locator("button[type=submit]").click()
    expect(dialog).to_be_hidden()
    expect(node(page, "outbox")).to_have_count(0)
    expect(panel).to_contain_text("Pixel-Calibrated")
    panel = open_node(page, "dev:dev_smoke01")
    expect(panel.locator(".line", has_text="@field")).to_be_visible()
    with database(root) as db:
        assert db.execute(
            "SELECT a.adb_serial, b.device_id, a.max_posts_per_day FROM platform_accounts a "
            "JOIN account_device_bindings b ON b.account_id = a.id WHERE a.handle='@field'"
        ).fetchone() == ("PIXSMOKE1", "dev_smoke01", 4)

    # The upload has no adapter events. The canvas reads it from row states.
    with database(root) as db:
        db.execute("UPDATE publications SET status='PUBLISHING' WHERE status='SCHEDULED'")
        db.execute("UPDATE android_devices SET status='BUSY'")
    page.evaluate("FW.canvas.refresh()")
    expect(card).to_have_class(re.compile("working"))
    expect(panel.locator(".inspector-live")).to_contain_text("Публікація")
    expect(page.locator("g[data-wire='qc>dev:dev_smoke01']")).to_have_class(re.compile(r"\bflow\b"))
    with database(root) as db:
        db.execute("UPDATE publications SET status='SCHEDULED' WHERE status='PUBLISHING'")
        db.execute("UPDATE android_devices SET status='ONLINE', temperature_c=46")
    page.evaluate("FW.canvas.refresh()")
    expect(card).to_have_class(re.compile("failed"))
    expect(card).to_contain_text("Перегрів")
    expect(page.locator("g[data-wire='qc>dev:dev_smoke01']")).to_have_class(re.compile("error"))
    with database(root) as db:
        db.execute("UPDATE android_devices SET temperature_c=34")
    page.evaluate("FW.canvas.refresh()")
    expect(card).not_to_have_class(re.compile("failed"))
    print("Phone card, limits, binding, live upload and overheating OK", flush=True)


def check_channels(page, root: Path) -> None:
    """A browser channel gets its own card. One video can need help on one channel only."""
    page.locator("#add").click()
    page.locator("#add-menu [role=menuitem]", has_text=re.compile("^Канал$")).click()
    dialog = page.locator("dialog[open]")
    dialog.locator("select[name=platform]").select_option("tiktok")
    dialog.locator("input[name=handle]").fill("@walks")
    dialog.locator("select[name=publish_mode]").select_option("camoufox")
    dialog.locator("button[type=submit]").click()
    expect(dialog).to_be_hidden()
    card = page.locator(".node.channel", has_text="@walks")
    expect(card).to_be_visible()
    expect(card.locator("svg.tiktok")).to_be_visible()
    panel = page.locator("#inspector")
    expect(panel.locator("h2")).to_have_text("@walks")
    expect(panel.get_by_role("button", name="Увійти")).to_be_visible()
    expect(panel.get_by_role("button", name="Опублікувати")).to_be_disabled()
    expect(panel).to_contain_text("Параметри")
    assert_hygiene(page, root, "channel")
    with database(root) as db:
        db.execute(
            "INSERT INTO publications(id,variant_id,account_id,platform,scheduled_at,status,created_at,updated_at) "
            "SELECT 'pub_other',variant_id,a.id,'tiktok',scheduled_at,'ACTION_REQUIRED',p.created_at,p.updated_at "
            "FROM publications p CROSS JOIN platform_accounts a WHERE p.id='pub_var_0' AND a.handle='@walks'"
        )
    open_mode(page, "videos")
    video = page.locator(".video-card:has([data-mark='cta'])")
    expect(video).to_contain_text("Потрібна дія")
    expect(video.locator(".video-marks svg:is(.youtube, .tiktok)")).to_have_count(2)
    video.click()
    # The custom dropdown (ui_select.js) keeps the native select as the backing control for tests.
    picker = dialog.locator("select[aria-label='Канал публікації']")
    expect(picker).to_have_value("pub_other")
    expect(dialog.get_by_text("Вирішити", exact=True)).to_be_visible()
    picker.select_option("pub_var_0")
    expect(dialog.get_by_text("Вирішити", exact=True)).to_have_count(0)
    assert_hygiene(page, root, "studio")
    expect(dialog.locator("a[href*='utm_content=var_0']")).to_have_text("example.com")
    expect(dialog.locator("video")).to_have_js_property("readyState", 4)
    page.keyboard.press("Escape")
    expect(dialog).to_be_hidden()
    print("Browser channel card, its settings and multi-channel delivery OK", flush=True)
