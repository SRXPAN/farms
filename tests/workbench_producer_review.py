"""AP2: verify evidence, sparse cohorts and editable series notes in Edge."""
import shutil
import sys
import tempfile
import time
from datetime import UTC, datetime, timedelta
from pathlib import Path

from playwright.sync_api import expect, sync_playwright
from workbench_farm import BASE, database, insert, poster, stamp, watch
from workbench_producer import serve


def seed(root, client, url):
    post = poster(client, url)
    brand = post("brands", name="Field Notes", slug="field", market_country="US", niche="Art", language="en-US")
    account = post("accounts", brand_id=brand, platform="youtube", handle="@notes")
    topic = post("topics", brand_id=brand, query="Міські маршрути")
    now = datetime.now(UTC)
    with database(root) as db:
        both = {"created_at": stamp(now - timedelta(days=30)), "updated_at": stamp(now)}
        insert(db, "sources", id="ap", url="topic://" + topic, origin_platform="topic", external_id=topic, status="CLIPPED", **both)
        for i in range(9):
            key = "ap_" + str(i)
            posted = now - timedelta(days=19 - 7 * (i // 3), hours=i)
            insert(db, "source_clips", id=key, source_id="ap", start_ms=i, end_ms=i + 1, status="READY", **both)
            insert(db, "variants", id=key, clip_id=key, brand_id=brand, recipe_id="topic_autopilot", language="en-US",
                   script_json='{"genre":"news","show_style":"mixed","hook_text":"City"}', status="READY", **both)
            insert(db, "topic_angles", id=key, topic_id=topic, variant_id=key, angle_title="Маршрут " + str(i), used_at=stamp(posted))
            insert(db, "publications", id=key, variant_id=key, account_id=account, platform="youtube", status="PUBLISHED",
                   post_url="https://example.test/" + key, scheduled_at=stamp(posted), published_at=stamp(posted), studio_visibility="public", **both)
            insert(db, "publication_metrics", publication_id=key, views=[100, 75, 50][i // 3], collected_at=stamp(posted + timedelta(hours=24)))


def check(page, url, shot):
    errors = watch(page, url)
    page.goto(url + "#analytics")
    page.locator("#side-brand button").click()
    page.locator("#brand-menu [role=menuitemradio]", has_text="Field Notes").click()
    panel = page.locator(".pg-panel").filter(has=page.get_by_role("heading", name="Огляд продюсера", exact=True))
    expect(panel.get_by_text("Гіпотеза", exact=False)).to_be_visible()
    if shot:
        panel.screenshot(path=shot)
    panel.get_by_role("button", name="Публікації", exact=True).click()
    proof = page.get_by_role("dialog", name="Публікації · @notes")
    expect(proof.get_by_role("link")).to_have_count(9)
    expect(proof.get_by_role("link").first).to_have_attribute("href", "https://example.test/ap_2")
    page.keyboard.press("Escape")
    panel.get_by_text("72 год", exact=True).click()
    expect(panel.get_by_text("0 вим. · 3 проп.", exact=True)).to_have_count(3)
    panel.locator("input[type=date]").fill("2020-01-01")
    expect(panel.get_by_text("Для першої вибірки", exact=False)).to_be_visible()
    panel.get_by_role("button", name="Пам’ять бренду").click()
    page.get_by_role("button", name="Редагувати нотатки").click()
    form = page.get_by_role("dialog", name="Нотатки · Міські маршрути")
    form.locator("[name=series]").fill("Мости")
    form.locator("[name=rubric]").fill("Історія")
    form.locator("[name=promise]").fill("Показати стару переправу")
    form.locator("[name=rejected]").fill("Реклама таксі")
    form.get_by_role("button", name="Зберегти нотатки").click()
    expect(page.get_by_text("Обіцянка · Показати стару переправу")).to_be_visible()
    page.keyboard.press("Escape")
    page.set_viewport_size({"width": 390, "height": 844})
    page.reload()
    panel.get_by_role("button", name="Пам’ять бренду").click()
    expect(page.get_by_text("Історія · Мости")).to_be_visible()
    expect(page.get_by_text("Відхилено · 1")).to_be_visible()
    page.keyboard.press("Escape")
    assert panel.evaluate("e => e.getBoundingClientRect().right <= innerWidth + 1")
    assert not errors, errors


if __name__ == "__main__":
    exe = Path(sys.argv[1]).resolve() if len(sys.argv) > 1 else BASE / "bin/factory.exe"
    (BASE / "temp").mkdir(exist_ok=True)
    tmp = tempfile.TemporaryDirectory(dir=BASE / "temp")
    try:
        farm = Path(tmp.name)
        shutil.copytree(BASE / "config", farm / "config")
        shutil.copyfile(BASE / ".env.example", farm / ".env")
        with sync_playwright() as pw:
            browser = pw.chromium.launch(channel="msedge", headless=True)
            with serve(exe, farm) as base:
                page = browser.new_page()
                seed(farm, page.request, base)
                check(page, base, sys.argv[2] if len(sys.argv) > 2 else None)
                page.close()
            browser.close()
    finally:
        for attempt in range(40):
            try:
                tmp.cleanup()
                break
            except PermissionError:
                if attempt == 39:
                    raise
                time.sleep(0.25)
    print("AP2 review and series notes OK")
