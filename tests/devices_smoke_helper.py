"""Device tab checks shared with tests/workbench_smoke.py (kept <= 400 lines per file)."""

from __future__ import annotations

import base64
import sqlite3
from contextlib import closing
from pathlib import Path

from playwright.sync_api import expect

_ONE_PIXEL_PNG = base64.b64decode(
    "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="
)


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


def check_devices_tab(page, tabs, root: Path) -> None:
    tabs[6].click()
    expect(page.locator("#devices-table table")).to_be_visible()
    expect(page.locator("#devices-table")).to_contain_text("Pixel-US-1")
    expect(page.locator("#devices-table")).to_contain_text("82%")
    page.locator("#devices-table button:text('Скріншот')").click()
    expect(page.locator("#device-preview img.device-shot")).to_be_visible()
    screen_btn = page.locator("#devices-table button:text('Екран (scrcpy)')")
    if screen_btn.is_disabled():
        assert "scrcpy" in (screen_btn.get_attribute("title") or "").lower()

    page.locator("#devices-table summary").click()
    page.locator("#devices-table input[name=label]").fill("Pixel-Calibrated")
    page.locator("#devices-table button:text('Зберегти')").click()
    expect(page.locator(".toast", has_text="збережено").last).to_be_visible()
    with closing(sqlite3.connect(root / "data/factory.db")) as db:
        assert db.execute("SELECT label FROM android_devices WHERE id='dev_smoke01'").fetchone() == ("Pixel-Calibrated",)

    # Verify Brands & Accounts offers adb_android and saves device binding
    with page.expect_response(lambda r: r.url.endswith("/api/accounts") and r.request.method == "GET"):
        tabs[1].click()
    page.locator("#accounts-table summary").first.click()
    mode_sel = page.locator("#accounts-table select[name=publish_mode]").first
    mode_sel.select_option("adb_android")
    page.locator("#accounts-table select[name=device_id]").first.select_option("dev_smoke01")
    page.locator("#accounts-table button:text('Зберегти')").first.click()
    expect(page.locator("#accounts-table")).to_contain_text("adb_android")
    print("Devices tab and adb_android binding OK", flush=True)
