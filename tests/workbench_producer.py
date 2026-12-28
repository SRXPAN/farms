"""AP1: isolated installed core, two editors, restart and restore in real Edge."""
import shutil
import subprocess
import sys
import tempfile
import time
from contextlib import contextmanager
from pathlib import Path

from playwright.sync_api import expect, sync_playwright
from workbench_farm import BASE, database, environment, poster, watch


@contextmanager
def serve(exe, root):
    with subprocess.Popen(
        [exe, "ui", "--addr", "127.0.0.1:0", "--no-browser"],
        cwd=root, env=environment(), stdout=subprocess.PIPE, encoding="utf8",
    ) as proc:
        try:
            url = proc.stdout.readline().split()[2]
            assert url.startswith("http://127.0.0.1:")
            yield url
        finally:
            proc.terminate()
            proc.wait(timeout=10)


def editor(page, url):
    page.goto(url)
    page.locator("#side-brand button").click()
    page.locator("#brand-menu [role=menuitemradio]", has_text="Field Notes").click()
    page.locator("#side-brand button").click()
    page.locator("#brand-settings").click()
    page.get_by_role("button", name="Цілі продюсера", exact=True).click()
    return page.get_by_role("dialog", name="Цілі продюсера · Field Notes")


def save(page, panel, status=200):
    with page.expect_response("**/producer-goal") as received:
        panel.get_by_role("button", name="Зберегти цілі").click()
    assert received.value.status == status, received.value.text()
    if status == 200:
        expect(panel).to_be_hidden()


def verify(browser, root, exe):
    with serve(exe, root) as url:
        ctx = browser.new_context()
        post = poster(ctx.request, url)
        brand = post("brands", name="Field Notes", slug="field", market_country="US", niche="Art", language="en-US")
        post("accounts", brand_id=brand, platform="youtube", handle="@notes")
        with database(root) as db:
            db.execute("UPDATE platform_accounts SET account_status='ACTIVE',max_posts_per_day=3")
            # geo_limit_clock updates a lock together with its quota.
            db.execute("UPDATE platform_accounts SET lock_daily_limit=2")
        a, b = ctx.new_page(), ctx.new_page()
        errors = watch(a, url)
        stale = []
        b.on("pageerror", lambda exc: stale.append(str(exc)))
        first, second = editor(a, url), editor(b, url)
        expect(first.locator("[name=enabled]")).not_to_be_checked()
        first.locator("[name=enabled]").check()
        first.get_by_role("checkbox", name="YouTube · @notes").check()
        metric = first.locator("select[name=metric]")
        metric.select_option("retention")
        expect(first.get_by_role("status")).to_contain_text("Бракує виміру")
        metric.select_option("profit")
        expect(first.get_by_role("status")).to_contain_text("немає доходу")
        metric.select_option("views")
        first.locator("[name=daily]").fill("6")
        first.locator("[name=topics]").fill("Київ\nЛьвів")
        first.locator("[name=budget]").fill("0")
        expect(first.get_by_role("status")).to_contain_text("До 2 відео")
        if len(sys.argv) > 2:
            first.screenshot(path=sys.argv[2])
        save(a, first)
        save(b, second, 409)
        expect(second.get_by_role("status")).to_contain_text("в іншому вікні")
        second.get_by_role("button", name="Оновити дані").click()
        b.get_by_role("button", name="Відкрити", exact=True).click()
        expect(second.get_by_text("Версія 1", exact=True)).to_be_visible()
        second.locator("[name=enabled]").uncheck()
        save(b, second)
        assert not errors and not stale, (errors, stale)
        ctx.close()
    with serve(exe, root) as url:
        page = browser.new_page(viewport={"width": 390, "height": 844})
        errors = watch(page, url)
        panel = editor(page, url)
        expect(panel.locator("[name=enabled]")).not_to_be_checked()
        panel.get_by_role("button", name="Повернути версію 1").click()
        page.get_by_role("button", name="Відновити", exact=True).click()
        expect(panel.get_by_text("Версія 3", exact=True)).to_be_visible()
        expect(panel.locator("[name=enabled]")).to_be_checked()
        expect(panel.locator("[name=budget]")).to_have_value("0")
        expect(panel.locator("[name=topics]")).to_have_value("Київ\nЛьвів")
        assert panel.locator(".drawer-body").evaluate("d => d.scrollWidth <= d.clientWidth + 1")
        if len(sys.argv) > 3:
            panel.screenshot(path=sys.argv[3])
        assert not errors, errors
        page.close()


if __name__ == "__main__":
    binary = Path(sys.argv[1]).resolve() if len(sys.argv) > 1 else BASE / "bin/factory.exe"
    (BASE / "temp").mkdir(exist_ok=True)
    tmp = tempfile.TemporaryDirectory(dir=BASE / "temp")
    try:
        farm = Path(tmp.name)
        shutil.copytree(BASE / "config", farm / "config")
        shutil.copyfile(BASE / ".env.example", farm / ".env")
        with sync_playwright() as pw:
            edge = pw.chromium.launch(channel="msedge", headless=True)
            verify(edge, farm, binary)
            edge.close()
    finally:
        # A Windows helper may briefly keep its parent's working directory open.
        for attempt in range(40):
            try:
                tmp.cleanup()
                break
            except PermissionError:
                if attempt == 39:
                    raise
                time.sleep(0.25)
    print("Producer goals: conflict, restart and restore OK")
