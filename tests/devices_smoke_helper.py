"""Phones, channels, donors and rules for tests/workbench_smoke.py (kept <= 400 lines per file)."""

from __future__ import annotations

import base64
import re
import sqlite3
from contextlib import closing
from pathlib import Path

from playwright.sync_api import expect
from workbench_canvas import node, open_node
from workbench_layout import assert_ui_hygiene, open_mode

_ONE_PIXEL_PNG = base64.b64decode(
    "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="
)


def check_policies(page, root: Path) -> None:
    """Selectors are saved immediately; a topic inherits until it has its own value."""

    def stored(table):
        with closing(sqlite3.connect(root / "data/factory.db")) as db:
            return db.execute(
                f"SELECT target_duration_preset,cta_rotation_mode,auto_approve_policy FROM {table}"
            ).fetchone()

    open_mode(page, "canvas")
    page.locator("#brand-filter").select_option(label="Field Notes")
    page.locator("#brand-settings").click()
    panel = page.locator("#inspector")
    expect(panel).to_contain_text("Правила відео")
    brand = panel.locator(".policy-bar select")
    expect(brand).to_have_count(3)
    assert [brand.nth(i).input_value() for i in range(3)] == ["short_40s", "ratio_80_20", "manual"]
    with page.expect_response(lambda r: r.request.method == "PUT" and r.url.endswith("/policy")) as reply:
        brand.nth(1).select_option("always")
    assert reply.value.ok
    assert stored("brands") == ("short_40s", "always", "manual")
    page.locator("#brand-filter").select_option("")
    panel = open_node(page, page.locator(".node.topic").get_attribute("data-node"))
    panel.get_by_role("button", name="Усі налаштування теми").click()
    dialog = page.locator("dialog[open]")
    topic = dialog.locator("select")
    expect(topic.nth(1)).to_have_value("")
    expect(topic.nth(1).locator("option").first).to_contain_text("У кожному")
    dialog.locator("input[name=posts_per_day]").fill("3")
    dialog.locator("button[type=submit]").click()
    expect(dialog).to_be_hidden()
    quick = panel.locator(".quick-policy select")
    for value in ("rewards_70s", ""):
        with page.expect_response(lambda r: r.request.method == "PUT" and r.url.endswith("/policy")) as reply:
            quick.select_option(value)
        assert reply.value.ok
        expect(quick).to_be_enabled()
        expect(quick).to_have_value(value)
        assert stored("topics") == (value or None, None, None)
    switch = panel.get_by_role("switch")
    switch.click()
    expect(panel.get_by_role("switch")).to_have_attribute("aria-checked", "true")
    with closing(sqlite3.connect(root / "data/factory.db")) as db:
        assert db.execute("SELECT posts_per_day, autopilot_enabled FROM topics").fetchone() == (3, 1)
    expect(page.locator(".node.topic")).to_contain_text("Чекає на автопілот")
    print("Brand rules, topic settings and topic autopilot OK", flush=True)


def check_badges(page) -> None:
    open_mode(page, "videos")
    gallery = page.locator("#view-videos")
    expect(gallery.locator("[data-badge='cta']")).to_have_attribute("title", "Партнерське посилання · example.com")
    expect(gallery.locator("[data-badge='qc-fail']")).to_have_attribute("title", "Звук занадто тихий")
    expect(gallery.locator("[data-badge='qc-pass']")).to_have_count(1)
    expect(gallery.locator("[data-badge='organic']")).to_have_count(5)
    print("QC and CTA badges OK", flush=True)


def check_donor_channel(page) -> None:
    """The "add" menu puts a new node on the canvas, the inspector pauses and removes it."""
    open_mode(page, "canvas")
    page.locator("#add").click()
    expect(page.locator("#add-menu [role=menuitem]")).to_have_count(7)
    page.locator("#add-menu [role=menuitem]", has_text="Донорський канал").click()
    dialog = page.locator("dialog.drawer[open]")
    dialog.locator("input[name=url]").fill("https://youtube.com/@sample")
    dialog.locator("button[type=submit]").click()
    expect(dialog).to_be_hidden()
    card = page.locator(".node.donor")
    expect(card).to_contain_text("@sample")
    key = card.get_attribute("data-node")
    wire = page.locator(f"g[data-wire='{key}>import'] .wire-base")
    assert wire.evaluate("p => p.getTotalLength()") > 12
    panel = page.locator("#inspector")
    expect(panel).to_contain_text("@sample")
    panel.get_by_role("button", name="Пауза").click()
    expect(card).to_contain_text("На паузі")
    panel.get_by_role("button", name="Видалити").click()
    page.locator("dialog.drawer.confirm[open] button.danger").click()
    expect(card).to_have_count(0)
    expect(panel).to_be_hidden()
    print("New node from the menu, pause and delete OK", flush=True)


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
    with closing(sqlite3.connect(root / "data/factory.db")) as db, db:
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
    for text in ("Pixel-US-1", "82%", "35°C", "Підключено", "Каналів ще немає"):
        expect(card).to_contain_text(text)
    expect(card.locator("svg.battery.ok")).to_be_visible()
    panel = open_node(page, "dev:dev_smoke01")
    for text in ("82%", "34.5 °C", "Останній знімок екрана"):
        expect(panel).to_contain_text(text)
    expect(panel.locator("img[src*='/media/devices/dev_smoke01']")).to_be_visible()
    for name in ("Відкрити екран", "Зняти UI Dump", "Сканувати ADB"):
        button = panel.get_by_role("button", name=name)
        expect(button).to_be_visible()
        assert button.is_enabled() or button.get_attribute("title"), name
    assert_ui_hygiene(page, root, "phone")
    panel.get_by_role("button", name="Змінити").click()
    dialog = page.locator("dialog.drawer[open]")
    dialog.locator("input[name=label]").fill("Pixel-Calibrated")
    dialog.locator("button[type=submit]").click()
    expect(dialog).to_be_hidden()
    expect(card).to_contain_text("Pixel-Calibrated")
    expect(panel.locator("h2")).to_have_text("Pixel-Calibrated")

    # Binding a channel moves it from the manual outbox to the phone.
    panel = open_node(page, "outbox")
    panel.locator(".line", has_text="@field").get_by_role("button", name="Налаштувати").click()
    expect(panel.locator("h2")).to_have_text("@field")
    panel.locator(".inspector-actions").get_by_role("button", name="Налаштувати").click()
    expect(dialog.locator("input[name=app_package]")).to_be_disabled()
    dialog.locator("select[name=publish_mode]").select_option("adb_android")
    dialog.locator("select[name=device_id]").select_option("dev_smoke01")
    dialog.locator("input[name=max_posts_per_day]").fill("4")
    dialog.locator("button[type=submit]").click()
    expect(dialog).to_be_hidden()
    expect(node(page, "outbox")).to_have_count(0)
    expect(card).to_contain_text("@field")
    expect(panel).to_contain_text("Смартфон Android")
    with closing(sqlite3.connect(root / "data/factory.db")) as db:
        assert db.execute(
            "SELECT a.adb_serial, b.device_id, a.max_posts_per_day FROM platform_accounts a "
            "JOIN account_device_bindings b ON b.account_id = a.id WHERE a.handle='@field'"
        ).fetchone() == ("PIXSMOKE1", "dev_smoke01", 4)

    # The upload has no adapter events. The canvas reads it from row states.
    with closing(sqlite3.connect(root / "data/factory.db")) as db, db:
        db.execute("UPDATE publications SET status='PUBLISHING' WHERE status='SCHEDULED'")
        db.execute("UPDATE android_devices SET status='BUSY'")
    page.evaluate("FW.canvas.refresh()")
    expect(card).to_have_class(re.compile("working"))
    expect(card).to_contain_text("Публікуємо відео")
    expect(page.locator("g[data-wire='qc>dev:dev_smoke01']")).to_have_class(re.compile(r"\bflow\b"))
    with closing(sqlite3.connect(root / "data/factory.db")) as db, db:
        db.execute("UPDATE publications SET status='SCHEDULED' WHERE status='PUBLISHING'")
        db.execute("UPDATE android_devices SET status='ONLINE', temperature_c=46")
    page.evaluate("FW.canvas.refresh()")
    expect(card).to_have_class(re.compile("tone-bad"))
    expect(card).to_contain_text("Телефон перегрівся")
    expect(page.locator("g[data-wire='qc>dev:dev_smoke01']")).to_have_class(re.compile("error"))
    with closing(sqlite3.connect(root / "data/factory.db")) as db, db:
        db.execute("UPDATE android_devices SET temperature_c=34")
    page.evaluate("FW.canvas.refresh()")
    expect(card).not_to_have_class(re.compile("tone-bad"))
    print("Phone card, limits, binding, live upload and overheating OK", flush=True)


def check_channels(page, root: Path) -> None:
    """A browser channel gets its own card. One video can need help on one channel only."""
    page.locator("#add").click()
    page.locator("#add-menu [role=menuitem]", has_text="Новий канал").click()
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
    expect(panel.get_by_role("button", name="Увійти (Camoufox)")).to_be_visible()
    expect(panel.get_by_role("button", name="Опублікувати зараз")).to_be_disabled()
    expect(panel).to_contain_text("Ліміти й публікація")
    panel.locator("summary", has_text="Правила бренду").click()
    expect(panel.locator("select[name=cta_rotation_mode]")).to_have_value("always")
    assert_ui_hygiene(page, root, "channel")
    with closing(sqlite3.connect(root / "data/factory.db")) as db, db:
        db.execute(
            "INSERT INTO publications(id,variant_id,account_id,platform,scheduled_at,status,created_at,updated_at) "
            "SELECT 'pub_other',variant_id,a.id,'tiktok',scheduled_at,'ACTION_REQUIRED',p.created_at,p.updated_at "
            "FROM publications p CROSS JOIN platform_accounts a WHERE p.id='pub_var_0' AND a.handle='@walks'"
        )
    open_mode(page, "videos")
    video = page.locator(".video-card:has([data-badge='cta'])")
    expect(video).to_contain_text("Потрібна ваша дія")
    expect(video.locator(".platform-logo")).to_have_count(2)
    video.click()
    picker = dialog.get_by_label("Канал публікації")
    expect(picker).to_have_value("pub_other")
    expect(dialog.get_by_text("Вирішити", exact=True)).to_be_visible()
    picker.select_option("pub_var_0")
    expect(dialog.get_by_text("Вирішити", exact=True)).to_have_count(0)
    assert_ui_hygiene(page, root, "studio")
    dialog.locator("summary", has_text="Партнерське посилання").click()
    expect(dialog.locator("code", has_text="example.com")).to_contain_text("utm_content=var_0")
    expect(dialog.locator("video")).to_have_js_property("readyState", 4)
    page.keyboard.press("Escape")
    expect(dialog).to_be_hidden()
    print("Browser channel card, its settings and multi-channel delivery OK", flush=True)
