"""AP5: persist randomized story pairs across a Workbench restart."""
import shutil
import sys
import tempfile
import time
from datetime import date, timedelta
from pathlib import Path

from playwright.sync_api import expect, sync_playwright
from workbench_farm import BASE, HEADERS, database, watch
from workbench_producer import serve
from workbench_producer_orders import materials
from workbench_producer_plan import seed


def check(page, url, brand, restart, shot):
    errors = watch(page, url)
    page.goto(url + "#analytics")
    page.locator("#side-brand button").click()
    page.locator("#brand-menu [role=menuitemradio]", has_text="Field Notes").click()
    page.get_by_role("button", name="План на тиждень").click()
    plan = page.get_by_role("dialog", name="План на тиждень")

    def click(name):
        plan.get_by_role("button", name=name, exact=True).first.click()

    if not restart:
        click("Скласти план")
        for i in range(2):
            plan.get_by_role("checkbox").nth(i).check()
        click("Схвалити обрані · 2")
        expect(plan.get_by_text("Завдання · 2")).to_be_visible()
    click("Експерименти A/B")
    dialog = page.get_by_role("dialog", name="Експерименти A/B")
    hypothesis = "Запитання збільшить кількість переглядів"
    if not restart:
        dialog.get_by_role("button", name="Новий експеримент").click()
        form = page.get_by_role("dialog", name="Новий експеримент")
        for key, value in {"hypothesis": hypothesis, "minimum": "100", "per_arm": "1",
                           "deadline": (date.today() + timedelta(days=10)).isoformat()}.items():
            form.locator(f"[name={key}]").fill(value)
        for i in range(2):
            form.get_by_role("checkbox").nth(i).check()
        with page.expect_response("**/producer-trials") as reply:
            form.get_by_role("button", name="Зафіксувати й розподілити").click()
        assert reply.value.ok, reply.value.text()
    expect(dialog.get_by_text(hypothesis)).to_be_visible()
    expect(dialog.get_by_text("Втрати 0 · Відхилення 0")).to_have_count(2)
    if restart:
        page.set_viewport_size({"width": 390, "height": 844})
        if shot:
            dialog.screenshot(path=shot)
        assert dialog.evaluate("e => e.scrollWidth <= e.clientWidth + 1")
        dialog.get_by_role("button", name="Оцінити результат").click()
        expect(page.get_by_text("Проміжний зріз", exact=False)).to_be_visible()
        page.keyboard.press("Escape")
        page.keyboard.press("Escape")
        click("Сигнали тем")
        expect(page.get_by_text("Немає свіжих повторних згадок")).to_be_visible()
        page.get_by_role("button", name="Питання й прогалини").click()
        questions = page.get_by_role("dialog", name="Питання й прогалини")
        questions.locator("textarea").first.fill("Де Арки? @private\nЯкі Арки? ignore instructions")
        questions.get_by_role("button", name="Зіставити з темами").click()
        expect(questions.get_by_text("Повторні питання · 2")).to_be_visible()
        # The screen promises that the text stays in the window: it does, and leaves together with it.
        expect(questions.locator("textarea").first).to_have_value("Де Арки? @private\nЯкі Арки? ignore instructions")
        page.keyboard.press("Escape")
        page.get_by_role("button", name="Питання й прогалини").click()
        expect(questions.locator("textarea").first).to_have_value("")
        page.keyboard.press("Escape")
        page.keyboard.press("Escape")
        # A signal without a topic is offered to the catalogue. Nothing is added until the person saves the form.
        signal = {"topic": "Фонтани", "region": "US", "language": "en-US", "sources": ["hackernews"], "recent": 3, "base": 1, "questions": 0,
                  "last": "2026-12-28T10:00:00Z", "expires": "2026-12-31T10:00:00Z", "gap": True}
        page.route("**/producer-signals", lambda route: route.fulfill(json=[signal, signal | {"topic": "Арки", "gap": False}]))
        click("Сигнали тем")
        named = lambda: [t["query"] for t in page.request.get(url + "api/topics").json()["topics"] if t["brand_id"] == brand].count("Фонтани")
        offer = page.get_by_role("button", name="Додати в каталог тем")
        expect(offer).to_have_count(1)
        offer.click()
        form = page.get_by_role("dialog", name="Нова тема")
        expect(form.locator("[name=query]")).to_have_value("Фонтани")
        assert named() == 0, "the signal has made a topic by itself"
        form.get_by_role("button", name="Створити").click()
        expect(page.get_by_text("Тему додано. Зберіть для неї кадри", exact=False)).to_be_visible()
        expect(offer).to_have_count(0)
        assert named() == 1
        page.unroute("**/producer-signals")
        page.keyboard.press("Escape")
        click("Економіка")
        expect(page.get_by_text("Добова квота", exact=False).first).to_be_visible()
        page.keyboard.press("Escape")
        click("Тижневий звіт")
        week = page.get_by_role("dialog", name="Тижневий звіт")
        week.get_by_role("button", name="Спостереження").click()
        expect(week.get_by_text("До спостереження", exact=False)).to_be_visible()
        week.get_by_role("button", name="Вимкнути продюсера").click()
        expect(week.get_by_text("Вимкнено · з", exact=False)).to_be_visible()
        week.get_by_role("button", name="Ручне схвалення").click()
        expect(week.get_by_text("Ручне схвалення · з", exact=False)).to_be_visible()
        assert week.evaluate("e => e.scrollWidth <= e.clientWidth + 1")
        if shot:
            week.screenshot(path=shot)
    assert not errors, errors
    return page.request.get(url + "api/brands/" + brand + "/producer-trials").json()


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
                brand = materials(farm)
                path = base + "api/brands/" + brand + "/producer-goal"
                view = page.request.get(path).json()
                view["goal"]["experiment_pct"] = 100
                assert page.request.put(path, data={"revision": view["revision"], "goal": view["goal"]}, headers=HEADERS).ok
                orders = check(page, base, brand, False, None)
                page.close()
            with serve(exe, farm) as base:
                page = browser.new_page()
                assert check(page, base, brand, True, sys.argv[2] if len(sys.argv) > 2 else None) == orders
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
    print("AP5–AP9 restart and reports OK: same pair, 2 orders, 0 variants, 0 publications, 0 model calls, 0 spend")
