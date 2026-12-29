"""Every service in a clean profile: the limits and the consent of a paid model, sources, channels, copies and programs.

    adapters/publisher/camoufox_browser/.venv/Scripts/python.exe -X utf8 tests/workbench_services.py [folder for pictures] [part ...]

A local server stands for the models. Services of the internet are answered inside the browser with replies of the same
form as in the Go tests, so nothing leaves the machine and nothing is paid.
"""

import json
import re
import shutil
import tempfile
from pathlib import Path

from playwright.sync_api import expect
from workbench_connections import blank, main
from workbench_farm import BASE, HEADERS, poster
from workbench_service import FIRST, MODEL, Scene, Service, farm, nowhere


def values(root: Path, **pairs: str) -> None:
    text = (root / ".env").read_text("utf-8")
    for key, value in pairs.items():
        line = f"{key}={value}"
        text = re.sub(rf"(?m)^{key}=.*$", lambda _, line=line: line, text) if re.search(rf"(?m)^{key}=", text) else f"{text}\n{line}\n"
    (root / ".env").write_text(text, "utf-8")


def stored(root: Path, key: str) -> str:
    found = re.search(rf"(?m)^{key}=(.*)$", (root / ".env").read_text("utf-8"))
    return found.group(1).strip() if found else ""


def completions(service: Service) -> list:
    """The keys of the requests that cost money. Doctor may read the list of models at any moment."""
    return [key for path, key in service.take() if path == "completions"]


def choose(scene: Scene, name: str, text: str) -> None:
    scene.window.locator(f".field:has([name={name}]) .ui-select-btn").click()
    scene.page.locator(".ui-select-menu button", has_text=text).click()


def themes(scene: Scene, name: str, *cards: str) -> None:
    """The page and the windows in both themes and on a narrow screen."""
    page = scene.page
    for theme, size in (("light", (1440, 900)), ("dark", (390, 844))):
        page.evaluate("t => { document.documentElement.dataset.theme = t; }", theme)
        page.set_viewport_size({"width": size[0], "height": size[1]})
        page.wait_for_timeout(500)
        for card in cards:
            scene.card(card).get_by_role("button").first.click()
            scene.window.locator(".int-form").wait_for()
            scene.shot(f"{name}-{card.replace(':', '-')}-{theme}")
            page.keyboard.press("Escape")
    page.set_viewport_size({"width": 1440, "height": 900})
    page.evaluate("document.documentElement.dataset.theme = 'light'")


def part_model(root: Path, scene: Scene, service: Service, texts: list) -> None:
    """A paid model: its list, the price of a trial, the limits, the local helper that disappears and the voice."""
    page, window = scene.page, scene.window
    blank(root)
    values(root, LLM_BASE_URL=service.address, LLM_MODEL="")
    with farm(root) as (url, lines):
        scene.open(url)
        scene.card().get_by_role("button").first.click()
        find = window.get_by_role("button", name="Показати моделі")
        find.click()
        expect(window.locator(".int-trouble")).to_contain_text("Спершу вставте ключ")
        window.locator("[name=LLM_API_KEY]").fill(FIRST)
        find.click()
        expect(window.locator("[name=LLM_MODEL]")).to_have_value(MODEL)
        assert service.take() == [("models", FIRST)] and not stored(root, "LLM_MODEL")
        window.locator("button[type=submit]").click()
        expect(window.locator(".badge").first).to_have_text("Підключено")
        scene.shot("31-model")
        page.keyboard.press("Escape")

        # A trial of a paid model names its cost first. A refusal sends nothing.
        trial, confirm = scene.card().get_by_role("button", name="Пробний запит"), page.locator("dialog.confirm[open]")
        service.take()
        trial.click()
        expect(confirm).to_contain_text("Платите ви")
        expect(confirm).to_contain_text("Ціну цієї моделі у програмі не вказано")
        scene.shot("32-consent")
        confirm.get_by_role("button", name="Скасувати").click()
        assert completions(service) == []

        limits = scene.card("llm:limits")
        limits.get_by_role("button").first.click()
        for name, value in (("LLM_MONTHLY_CAP_USD", "10"),):
            window.locator(f"[name={name}]").fill(value)
        window.locator("button[type=submit]").click()
        expect(window.locator(".int-trouble")).to_contain_text("вкажіть обидві ціни")
        for name, value in (("LLM_INPUT_USD_PER_MILLION", "0.3"), ("LLM_OUTPUT_USD_PER_MILLION", "2.5"), ("LLM_DAILY_TOKEN_LIMIT", "3000")):
            window.locator(f"[name={name}]").fill(value)
        # The badge says the same before the save. The file is written when the answer is here.
        with page.expect_response(lambda r: r.url.endswith("/api/integrations") and r.request.method == "POST") as saved:
            window.locator("button[type=submit]").click()
        assert saved.value.ok, saved.value.text()
        expect(window.locator(".badge").first).to_have_text("Діють")
        scene.shot("33-limits")
        page.keyboard.press("Escape")
        assert stored(root, "LLM_PRICED_MODEL") == MODEL
        trial.click()
        expect(confirm).to_contain_text("не дорожче за $0,0054")
        confirm.get_by_role("button", name="Надіслати").click()
        expect(page.locator("#toasts")).to_contain_text("відповіла за")
        assert completions(service) == [FIRST]
        expect(limits).to_contain_text("Сьогодні 2 з 3 000 токенів")

        # The local helper: found, connected, then gone. The paid model does not take its work without a permission.
        local = Service()
        local.known.add("")
        scene.card("llm:local").get_by_role("button").first.click()
        window.get_by_text("Додаткові налаштування").click()
        window.locator("[name=LOCAL_LLM_BASE_URL]").fill(local.address)
        window.get_by_role("button", name="Показати моделі").click()
        expect(window.locator("[name=LOCAL_LLM_MODEL]")).to_have_value(MODEL)
        window.locator("button[type=submit]").click()
        expect(window.locator(".badge").first).to_have_text("Підключено")
        assert stored(root, "LLM_PAID_FALLBACK") == "false"
        local.shutdown()
        local.server_close()
        window.get_by_role("button", name="Перевірити").click()
        expect(window.locator(".badge").first).to_have_text("Немає зв’язку")
        expect(window).to_contain_text("Запустіть його сервер")
        choose(scene, "LLM_PAID_FALLBACK", "Дозволити платну модель")
        window.locator("button[type=submit]").click()
        expect(page.locator("#toasts")).to_contain_text("Зміни діють")
        assert stored(root, "LLM_PAID_FALLBACK") == "true"
        scene.shot("34-local-gone")
        page.keyboard.press("Escape")

        voice = scene.card("voice")
        expect(voice).to_contain_text("Автоматично")
        voice.get_by_role("button").first.click()
        expect(window).to_contain_text("Edge отримує текст")
        choose(scene, "TTS_PROVIDER", "Лише на цьому ПК")
        window.locator("button[type=submit]").click()
        expect(window.locator(".badge").first).to_have_text("На цьому ПК")
        page.keyboard.press("Escape")
        themes(scene, "35", "llm", "llm:limits", "voice")
    texts.append("".join(lines))
    nowhere(root, texts, FIRST)


def answer(page, path: str, status: int, body: dict) -> None:
    """A reply of the core in the form the Go tests check, for a service that lives in the internet."""
    page.unroute(f"**/api/{path}")
    page.route(f"**/api/{path}", lambda route: route.fulfill(status=status, content_type="application/json", body=json.dumps(body)))


def part_media(root: Path, scene: Scene, service: Service, texts: list) -> None:
    """Sources of pictures and facts: a trial with the origin, the author and the terms, no key, no internet, no quota."""
    page, window = scene.page, scene.window
    blank(root)
    with farm(root) as (url, lines):
        scene.open(url)
        scene.card("stocks:pexels").get_by_role("button").first.click()
        query, go = window.locator("[name=trial]"), window.get_by_role("button", name="Шукати")
        query.fill("ранкове місто")
        go.click()
        expect(window.locator(".int-trial")).to_contain_text("вставте ключ")
        window.locator("[name=PEXELS_API_KEY]").fill(FIRST)
        go.click()
        expect(window.locator(".int-trial")).to_contain_text("Pexels не відповідає")
        assert not (root / ".env.vault").exists(), "a trial has stored the key"

        found = {"title": "a morning city", "author": "Ann Lee", "page": "https://www.pexels.com/video/a-morning-city-1/", "licence": "Pexels License",
                 "terms": "https://www.pexels.com/license/", "seconds": 12.4}
        answer(page, "integrations/search", 200, {"items": [found] * 3, "kind": "ok", "detail": "Pexels приймає ключ. Залишилося запитів цього місяця: 19998 з 20000"})
        go.click()
        trial = window.locator(".int-trial")
        for word in ("a morning city", "Автор: Ann Lee", "Pexels License", "19998 з 20000"):
            expect(trial).to_contain_text(word)
        expect(trial.get_by_role("link", name="a morning city").first).to_have_attribute("href", found["page"])
        scene.shot("41-search")
        answer(page, "integrations/search", 422, {"error": "Pexels приймає ключ, але ліміт зараз вичерпано", "kind": "limit"})
        go.click()
        expect(trial).to_contain_text("сервіс запрацює, коли ліміт оновиться")
        scene.shot("42-quota")
        page.unroute("**/api/integrations/search")

        window.locator("button[type=submit]").click()
        expect(window.locator(".int-trouble")).to_contain_text("Pexels не відповідає")
        window.get_by_role("button", name="Зберегти без перевірки").click()
        expect(window.locator(".badge").first).to_have_text("Немає зв’язку")
        page.keyboard.press("Escape")

        # Commons has neither a key nor a switch, only a trial and its terms.
        commons = scene.card("stocks:commons")
        commons.get_by_role("button").first.click()
        expect(window).to_contain_text("Ключ не потрібен")
        expect(window.get_by_role("button", name="Від’єднати")).to_have_count(0)
        expect(window.locator("button[type=submit]")).to_have_count(0)
        window.get_by_role("button", name="Перевірити").click()
        expect(window.locator(".badge").first).to_have_text("Немає зв’язку")
        scene.shot("43-commons")
        page.keyboard.press("Escape")
        scene.card("research").get_by_role("button").first.click()
        window.locator("[name=RESEARCH_NEWS]").fill("https://news.example.com/world")
        window.locator("button[type=submit]").click()
        expect(window.locator(".int-trouble")).to_contain_text("не схоже на адресу сайту")
        page.keyboard.press("Escape")  # the refused address is still typed, so the window asks
        page.get_by_role("dialog", name="Закрити без збереження?").locator("footer").get_by_role("button", name="Закрити", exact=True).click()
        expect(window).to_have_count(0)
        themes(scene, "44", "stocks:pexels", "research")
    texts.append("".join(lines))
    nowhere(root, texts, FIRST)


def part_social(root: Path, scene: Scene, service: Service, texts: list) -> None:
    """Channels: whose account it is, an expired session, a key of Threads, another account and the term of the key."""
    page, window = scene.page, scene.window
    blank(root)
    with farm(root) as (url, lines):
        post = poster(page.request, url)
        brand = post("brands", name="Перший бренд", slug="first", market_country="UA", niche="Міста", language="uk-UA")
        ids = {p: post("accounts", brand_id=brand, platform=p, handle=h) for p, h in (("youtube", "@first.video"), ("tiktok", "@first.tok"), ("threads", "@first.text"))}
        for name, mode, visibility in (("youtube", "camoufox", "unlisted"), ("threads", "official_api", "public")):
            reply = page.request.post(f"{url}api/accounts/{ids[name]}/publisher", data={"publish_mode": mode, "default_visibility": visibility}, headers=HEADERS)
            assert reply.ok, reply.text()
        scene.open(url)
        channels = scene.view.locator("[data-key=channels]")
        expect(channels.locator(".line")).to_have_count(2)
        tube = channels.locator(".line", has_text="@first.video")
        for word in ("Перший бренд", "Браузер", "Потрібен вхід"):
            expect(tube).to_contain_text(word)
        expect(tube.get_by_role("button", name="Увійти")).to_be_visible()
        expect(channels).not_to_contain_text("@first.tok")
        scene.shot("51-channels")

        scene.card("meta:threads").get_by_role("button").first.click()
        expect(window).to_contain_text("threads_content_publish")
        window.locator("[name=THREADS_ACCESS_TOKEN]").fill(FIRST)
        find = window.get_by_role("button", name="Знайти акаунт")
        find.click()
        expect(window.locator(".int-trouble")).to_contain_text("Threads не відповідає")
        answer(page, "integrations/options", 200, {"field": "THREADS_USER_ID", "options": [{"value": "701", "label": "@other.text"}], "detail": "", "also": None})
        find.click()
        expect(window.locator("[name=THREADS_USER_ID]")).to_have_value("701")
        window.locator("[name=META_MEDIA_BASE_URL]").fill("https://media.example.com")
        window.locator("button[type=submit]").click()
        window.get_by_role("button", name="Зберегти без перевірки").click()
        expect(window.locator(".badge").first).to_have_text("Немає зв’язку")

        # The core answers for real except for the name of the account, which only the platform knows.
        view = {"channel": {"id": ids["threads"], "handle": "@first.text", "brand": "Перший бренд", "visibility": "public", "waiting": 2},
                "account": "@other.text", "confirmed": False, "renewable": True, "key": {"until": "2027-02-26T10:00:00.000Z"}}
        page.route("**/api/integrations/channel*", lambda route: route.fulfill(status=200, content_type="application/json",
            body=json.dumps(view | {"confirmed": route.request.method == "POST"})))
        page.keyboard.press("Escape")
        scene.card("meta:threads").get_by_role("button").first.click()
        social = window.locator(".int-social")
        for word in ("Перший бренд", "@first.text", "@other.text", "Публічне", "Черга чекає", "26 лютого 2027"):
            expect(social).to_contain_text(word)
        scene.shot("52-other-account")
        social.get_by_role("button", name="Це акаунт цього каналу").click()
        confirm = page.locator("dialog.confirm[open]")
        expect(confirm).to_contain_text("виходитимуть в акаунті @other.text")
        confirm.get_by_role("button", name="Підтвердити").click()
        expect(social).not_to_contain_text("Черга чекає")
        page.unroute("**/api/integrations/channel*")
        window.get_by_role("button", name="Від’єднати").click()
        expect(confirm).to_contain_text("черга цього акаунта зупиниться")
        scene.shot("53-disconnect")
        confirm.get_by_role("button", name="Від’єднати").click()
        expect(window.locator(".badge").first).to_have_text("Не підключено")
        assert not stored(root, "THREADS_USER_ID")
        page.unroute("**/api/integrations/options")
        page.keyboard.press("Escape")
        themes(scene, "54", "meta:instagram", "meta:threads")
    texts.append("".join(lines))
    nowhere(root, texts, FIRST)


def part_copies(root: Path, scene: Scene, service: Service, texts: list) -> None:
    """Copies in another place: the schedule, a folder that disappears, a trial restore, restic and the keys of the tracker."""
    page, window = scene.page, scene.window
    blank(root)
    shelf = root / "Інший диск"
    shelf.mkdir()
    with tempfile.TemporaryDirectory(prefix="farm-copies-", ignore_cleanup_errors=True) as other, farm(root) as (url, lines):
        scene.open(url)
        scene.card("backup:copy").get_by_role("button").first.click()
        folder = window.locator("[name=BACKUP_COPY_DIR]")
        folder.fill(str(shelf))
        window.locator("button[type=submit]").click()
        expect(window.locator(".int-trouble")).to_contain_text("лежить у самій програмі")
        place = Path(other) / "Копії"
        place.mkdir()
        folder.fill(str(place))
        window.locator("button[type=submit]").click()
        expect(window.locator(".badge").first).to_have_text("Підключено")
        window.get_by_role("button", name="Зробити копію зараз").click()
        expect(window).to_contain_text("Останню копію збережено")
        assert len(list(place.rglob("factory_*.db"))) == 1
        window.get_by_role("button", name="Перевірити відновлення").click()
        expect(window).to_contain_text("З неї можна відновитися")
        expect(window).to_contain_text("Робоча база не змінилася")
        scene.shot("61-trial")
        shutil.rmtree(place)
        window.get_by_role("button", name="Перевірити", exact=True).click()
        expect(window.locator(".badge").first).to_have_text("Немає зв’язку")
        scene.shot("62-drive-gone")
        page.keyboard.press("Escape")

        plan = scene.card("backup:plan")
        expect(plan).to_contain_text("Копія щодня")
        plan.get_by_role("button").first.click()
        choose(scene, "BACKUP_EVERY_HOURS", "Кожні 6 годин")
        window.locator("[name=BACKUP_KEEP_COUNT]").fill("0")
        window.locator("button[type=submit]").click()
        expect(window.locator(".int-trouble")).to_contain_text("від 1 до 365")
        window.locator("[name=BACKUP_KEEP_COUNT]").fill("30")
        window.locator("button[type=submit]").click()
        expect(plan).to_contain_text("Копія кожні 6 годин")
        window.get_by_text("Перехід на інший комп’ютер").click()
        expect(window).to_contain_text("введіть ключі заново")
        scene.shot("63-plan")
        page.keyboard.press("Escape")

        # restic without the program, then with the real one when the workshop has it.
        scene.card("backup:restic").get_by_role("button").first.click()
        window.locator("[name=RESTIC_REPOSITORY]").fill(str(Path(other) / "restic"))
        create = window.get_by_role("button", name="Створити сховище")
        if not shutil.which("restic"):
            create.click()
            expect(window).to_contain_text("restic не знайдено")
        if tools := sorted((BASE / "tools/restic").glob("restic*.exe")):
            window.get_by_text("Додаткові налаштування").click()
            window.locator("[name=RESTIC_PATH]").fill(str(tools[-1]))
            create.click()
            expect(window.locator(".badge").first).to_have_text("Підключено", timeout=20000)
            secret = (root / "data/restic/password.txt").read_text("utf-8")
            assert len(secret) > 30 and not any(secret in text for text in texts), "the password of restic was shown"
            window.get_by_role("button", name="Зробити копію зараз").click()
            expect(window.locator(".callout")).to_contain_text("недоступна", timeout=20000)  # the folder is still gone, restic has its copy
            window.get_by_role("button", name="Перевірити відновлення").click()
            expect(window).to_contain_text("З неї можна відновитися", timeout=20000)
            scene.shot("64-restic")
        page.keyboard.press("Escape")

        scene.card("tracker").get_by_role("button").first.click()
        window.get_by_role("button", name="Створити ключі").click()
        read, sign = window.locator("[name=TRACKER_PULL_TOKEN]").input_value(), window.locator("[name=TRACKER_SIGNING_SECRET]").input_value()
        assert len(read) == len(sign) == 48 and read != sign
        expect(window).to_contain_text("TRACKER_POSTBACK_TOKEN")
        window.locator("[name=TRACKER_ORIGIN]").fill("https://go.example.com")
        window.locator("button[type=submit]").click()
        expect(window.locator(".int-trouble")).to_contain_text("Трекер не відповідає")
        scene.shot("65-tracker")
        window.get_by_role("button", name="Зберегти без перевірки").click()
        expect(window.locator(".badge").first).to_have_text("Немає зв’язку")
        page.keyboard.press("Escape")
        themes(scene, "66", "backup:plan", "backup:copy", "backup:restic", "tracker")
    texts.append("".join(lines))
    nowhere(root, texts, read, sign)


PARTS = {"model": part_model, "media": part_media, "social": part_social, "copies": part_copies}

if __name__ == "__main__":
    main(PARTS, __file__)
