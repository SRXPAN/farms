"""AP3: verify a local weekly draft in Edge."""
import shutil
import sys
import tempfile
import time
from pathlib import Path

from playwright.sync_api import expect, sync_playwright
from workbench_farm import BASE, HEADERS, database, poster, watch
from workbench_producer import serve


def seed(root, client, url):
    post = poster(client, url)
    brand = post("brands", name="Field Notes", slug="field", market_country="US", niche="Art", language="en-US")
    account = post("accounts", brand_id=brand, platform="youtube", handle="@notes")
    topics = [post("topics", brand_id=brand, query=name) for name in ("Арки", "Мости", "Вежі", "Площі")]
    with database(root) as db:
        db.execute("UPDATE platform_accounts SET account_status='ACTIVE',max_posts_per_day=3")
        db.execute("UPDATE topics SET min_clean_shots=1")
        for topic in topics:
            db.execute("""INSERT INTO topic_shots(id,topic_id,source_url,file_path,thumb_path,duration_ms,is_clean,created_at)
                       VALUES(?,?,'',?,'',3000,1,'2026-01-01')""", (topic, topic, topic))
    goal = {"enabled": True, "channels": [account], "metric": "views", "timezone": "Europe/Kyiv", "daily": 3, "days": 1}
    response = client.put(url + "api/brands/" + brand + "/producer-goal", headers=HEADERS, data={"goal": goal})
    assert response.ok, response.text()


def check(page, url, shot):
    errors = watch(page, url)
    page.goto(url + "#analytics")
    page.locator("#side-brand button").click()
    page.locator("#brand-menu [role=menuitemradio]", has_text="Field Notes").click()
    page.get_by_role("button", name="План на тиждень").click()
    plan = page.get_by_role("dialog", name="План на тиждень")

    def click(name):
        plan.get_by_role("button", name=name, exact=True).first.click()

    click("Скласти план")
    expect(plan.get_by_text("Пропозицій 3", exact=False)).to_be_visible()
    click("Закріпити")
    expect(plan.get_by_text("Арки · закріплено")).to_be_visible()
    if shot:
        plan.screenshot(path=shot)
    for action, version in (("Замінити", 3), ("Відхилити", 4)):
        click(action)
        dialog = page.get_by_role("dialog", name=action + " ·", exact=False)
        dialog.locator("textarea").fill("Схожа тема")
        dialog.get_by_role("button", name=action).click()
        expect(plan.get_by_text(f"Версія {version} ·", exact=False)).to_be_visible()
    click("Порівняти версії")
    expect(page.get_by_text("Причина · Схожа тема")).to_be_visible()
    page.keyboard.press("Escape")
    click("Перерахувати решту")
    expect(plan.get_by_text("Версія 5 ·", exact=False)).to_be_visible()
    page.keyboard.press("Escape")
    page.set_viewport_size({"width": 390, "height": 844})
    page.reload()
    page.get_by_role("button", name="План на тиждень").click()
    expect(plan.get_by_text("Арки · закріплено")).to_be_visible()
    expect(plan.get_by_text("Пропозицій 2", exact=False)).to_be_visible()
    assert plan.evaluate("e => e.scrollWidth <= e.clientWidth + 1")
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
    print("AP3 weekly plan OK")
