"""AP4: race two approvals and restart the farm in Edge."""
import shutil
import sys
import tempfile
import time
from pathlib import Path

from playwright.sync_api import expect, sync_playwright
from workbench_farm import BASE, HEADERS, database, watch
from workbench_producer import serve
from workbench_producer_plan import seed


def materials(root):
    with database(root) as db:
        for i in range(1, 6):
            db.execute("""INSERT INTO topic_shots(id,topic_id,source_url,file_path,thumb_path,duration_ms,is_clean,created_at)
                       SELECT id||?,id,'',id||?,'',3000,1,'2026-01-01' FROM topics""", (i, i))
        db.execute("""INSERT INTO footage_rights(rights_key,brand_id,kind,updated_at)
                   SELECT 'path:'||s.file_path,t.brand_id,'own','2026-01-01' FROM topic_shots s JOIN topics t ON t.id=s.topic_id""")
        return db.execute("SELECT id FROM brands WHERE slug='field'").fetchone()[0]


def check(page, url, brand, restart, shot):
    errors = watch(page, url)
    page.goto(url + "#analytics")
    page.locator("#side-brand button").click()
    page.locator("#brand-menu [role=menuitemradio]", has_text="Field Notes").click()
    page.get_by_role("button", name="План на тиждень").click()
    plan = page.get_by_role("dialog", name="План на тиждень")

    def click(name):
        plan.get_by_role("button", name=name, exact=True).first.click()

    path = url + "api/brands/" + brand + "/producer-orders"
    if not restart:
        click("Скласти план")
        click("Замінити")
        dialog = page.get_by_role("dialog", name="Замінити ·", exact=False)
        dialog.locator("textarea").fill("Схожа тема")
        dialog.get_by_role("button", name="Замінити").click()
        expect(plan.get_by_text("Версія 2 ·", exact=False)).to_be_visible()
        for i in range(2):
            plan.get_by_role("checkbox").nth(i).check()
        # Mirror the real UI approval while its first request is in flight.
        page.evaluate("""() => {
          const send = window.fetch;
          window.fetch = (...args) => {
            if (String(args[0]).endsWith('/producer-orders')) {
              const both = Promise.all([send(...args), send(...args)]);
              window.replies = both.then(rs => Promise.all(rs.map(r => r.clone().json())));
              return both.then(rs => rs[0]);
            }
            return send(...args);
          };
        }""")
        click("Схвалити обрані · 2")
        replies = page.evaluate("() => window.replies")
        assert len(replies) == 2 and replies[0] == replies[1], replies
    expect(plan.get_by_text("Завдання · 2")).to_be_visible()
    expect(plan.get_by_role("button", name="Написати сценарій")).to_have_count(2)
    if restart:
        page.set_viewport_size({"width": 390, "height": 844})
        if shot:
            plan.screenshot(path=shot)
        assert plan.evaluate("e => e.scrollWidth <= e.clientWidth + 1")
    assert not errors, errors
    return page.request.get(path.replace("producer-orders", "producer-plan"), headers=HEADERS).json()["orders"]


def recover(page, url, brand, farm):
    """The model does not answer: the order says so, may be tried again and may be given up."""
    page.goto(url)
    page.evaluate("brand => { FW.producerPlan('brands/' + brand + '/producer-plan'); }", brand)
    plan = page.get_by_role("dialog", name="План на тиждень")
    plan.get_by_role("button", name="Написати сценарій").first.click()
    # The end of the work shows by itself, nobody presses «Оновити стан».
    expect(plan.get_by_text("Не вдалося написати", exact=False).first).to_be_visible(timeout=60000)
    with database(farm) as db:
        states = [r[0] for r in db.execute("SELECT state FROM producer_orders ORDER BY state")]
    assert states == ["failed", "queued"], states
    with page.expect_response(lambda r: r.url.endswith("/write")) as again:
        plan.get_by_role("button", name="Спробувати ще раз").click()
    assert again.value.ok, again.value.text()
    expect(plan.get_by_role("button", name="Спробувати ще раз")).to_be_visible(timeout=60000)
    card = plan.locator(".stack", has=page.get_by_role("button", name="Спробувати ще раз")).last
    with page.expect_response(lambda r: r.request.method == "DELETE") as gone:
        card.get_by_role("button", name="Скасувати завдання").click()
    assert gone.value.ok, gone.value.text()
    expect(plan.get_by_role("button", name="Спробувати ще раз")).to_have_count(0)
    with database(farm) as db:
        states = [r[0] for r in db.execute("SELECT state FROM producer_orders ORDER BY state")]
    assert states == ["cancelled", "queued"], states


if __name__ == "__main__":
    exe = Path(sys.argv[1]).resolve() if len(sys.argv) > 1 else BASE / "bin/factory.exe"
    (BASE / "temp").mkdir(exist_ok=True)
    tmp = tempfile.TemporaryDirectory(dir=BASE / "temp")
    try:
        farm = Path(tmp.name)
        shutil.copytree(BASE / "config", farm / "config")
        env = (BASE / ".env.example").read_text(encoding="utf8")
        # Nobody listens there: a model running on this PC takes no part in the check.
        env += "\nLLM_PROVIDER=lmstudio\nLLM_BASE_URL=http://127.0.0.1:9/v1\nLLM_MODEL=qwen\nLOCAL_LLM_BASE_URL=\n"
        (farm / ".env").write_text(env, encoding="utf8")
        with sync_playwright() as pw:
            browser = pw.chromium.launch(channel="msedge", headless=True)
            with serve(exe, farm) as base:
                page = browser.new_page()
                seed(farm, page.request, base)
                brand = materials(farm)
                orders = check(page, base, brand, False, None)
                page.close()
            with serve(exe, farm) as base:
                page = browser.new_page()
                assert check(page, base, brand, True, sys.argv[2] if len(sys.argv) > 2 else None) == orders
                page.close()
                page = browser.new_page()
                recover(page, base, brand, farm)
                page.close()
            browser.close()
            with database(farm) as db:
                counts = db.execute("""SELECT (SELECT count(*) FROM producer_orders),
                  (SELECT count(*) FROM variants),(SELECT count(*) FROM publications),
                  (SELECT count(*) FROM llm_usage),(SELECT coalesce(sum(cost_micro),0) FROM llm_usage)""").fetchone()
                assert tuple(counts) == (2, 0, 0, 0, 0), counts
    finally:
        for attempt in range(40):
            try:
                tmp.cleanup()
                break
            except PermissionError:
                if attempt == 39:
                    raise
                time.sleep(0.25)
    print("AP4 restart OK: 2 orders, 0 variants, 0 publications, 0 model calls, 0 spend")
