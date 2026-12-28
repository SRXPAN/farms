"""Telegram in a clean profile: from no bot to a confirmed message, then the faults, a restart and the end.

    adapters/publisher/camoufox_browser/.venv/Scripts/python.exe -X utf8 tests/workbench_telegram.py [folder for pictures] [link] [life]

A Bot API server on this computer stands for Telegram. Nothing leaves the machine and no real bot is needed.
"""

import subprocess
import sys
import tempfile
import threading
from pathlib import Path

from playwright.sync_api import expect, sync_playwright
from telegram_service import FARM, HOOKED, OTHER, Telegram
from workbench_connections import blank
from workbench_farm import BASE, HEADERS
from workbench_service import Scene, farm, nowhere

READER = "import sys,cv2; print(cv2.QRCodeDetector().detectAndDecode(cv2.imread(sys.argv[1]))[0])"


def prepare(root: Path, tg: Telegram, extra: str = "") -> None:
    blank(root)
    path = root / ".env"
    text = path.read_text("utf-8").replace("TELEGRAM_API_URL=\n", f"TELEGRAM_API_URL={tg.address}\n")
    for line in extra.splitlines():
        name = line.split("=")[0]
        text = "\n".join(line if row.startswith(name + "=") else row for row in text.split("\n"))
    path.write_text(text, "utf-8", newline="")


def choose(scene: Scene, name: str, option: str) -> None:
    scene.window.locator(f".ui-select:has([name='{name}']) .ui-select-btn").click()
    scene.page.locator(".ui-select-menu button", has_text=option).first.click()


def allowed(scene: Scene, role: str) -> None:
    """The list shows a choice at once, the core knows it a moment later."""
    for _ in range(50):
        people = scene.page.request.get(scene.url + "api/telegram", headers=HEADERS).json()["people"]
        if people[0]["role"] == role:
            return
        scene.page.wait_for_timeout(100)
    raise AssertionError(people)


def key(scene: Scene, value: str) -> None:
    scene.window.locator("[name=token]").fill(value)
    scene.window.get_by_role("button", name="Далі").click()


def linked(scene: Scene, tg: Telegram, folder: Path) -> None:
    """The first bot: refusals change nothing, the picture leads to the bot, a wrong person can be turned away."""
    window = scene.window
    scene.open()
    scene.card("telegram").get_by_role("button").first.click()
    expect(window).to_contain_text("Чи потрібно")
    scene.shot("31-start")
    window.get_by_role("button", name="Створити бота").click()
    expect(window.get_by_role("link", name="Відкрити @BotFather")).to_have_attribute("href", "https://t.me/BotFather")
    for word in ("/newbot", "Напишіть назву", "«bot»", "ніколи не просить номер телефону"):
        expect(window).to_contain_text(word)
    scene.shot("32-create")
    before = (folder / ".env").read_bytes()
    for value, words in (("my_farm_bot", "не схоже на ключ"), ("999:wrong", "не приймає цей ключ"), (HOOKED, "уже працює з іншим сервісом")):
        key(scene, value)
        expect(window.locator(".int-trouble")).to_contain_text(words)
    assert (folder / ".env").read_bytes() == before and not (folder / ".env.vault").exists()
    assert not {"deleteWebhook", "setWebhook", "logOut", "close", "getUpdates"} & {m for _, m in tg.asked}, "a bot of somebody else was touched"
    scene.shot("33-refused")

    window.get_by_role("button", name="Назад").click()
    window.get_by_role("button", name="У мене є бот").click()
    expect(window.locator("[name=token]")).to_be_focused()
    key(scene, FARM)
    expect(window).to_contain_text("Відкрийте @my_farm_bot у Telegram")
    link = window.get_by_role("link", name="Відкрити в Telegram").get_attribute("href")
    picture = folder / "qr.png"
    window.locator(".tg-qr").screenshot(path=picture)
    reader = BASE / "adapters/renderer/ffmpeg_stable_ts/.venv/Scripts/python.exe"
    seen = subprocess.run([reader, "-c", READER, picture], capture_output=True, text=True, check=True).stdout.strip()
    assert seen == link and link.startswith("https://t.me/my_farm_bot?start=") and FARM.split(":")[1] not in link, (seen, link)
    scene.shot("34-link")
    code = link.partition("start=")[2]

    tg.write(FARM, 900, "/start", "Чужий")
    tg.write(FARM, 900, "/start wrong-code", "Чужий")
    tg.write(FARM, 900, "/start " + code, "Чужий")
    expect(window).to_contain_text("Це ви?")
    expect(window).to_contain_text("Чужий")
    assert (folder / ".env").read_bytes() == before
    window.get_by_role("button", name="Ні, інший акаунт").click()
    expect(window).to_contain_text("Відкрийте @my_farm_bot у Telegram")
    fresh = window.get_by_role("link", name="Відкрити в Telegram").get_attribute("href").partition("start=")[2]
    assert fresh != code
    tg.write(FARM, 55, "/start " + code)
    tg.write(FARM, 55, "/start " + fresh)
    expect(window).to_contain_text("Оля")
    expect(window).to_contain_text("@user55")
    scene.shot("35-found")
    window.get_by_role("button", name="Так, це я").click()
    expect(window.locator(".badge").first).to_have_text("Підключено")
    expect(window).to_contain_text("@my_farm_bot")
    assert not [m for m in tg.take() if "Frankenstein" in m["text"]], "a message nobody asked for"


def confirmed(scene: Scene, tg: Telegram) -> None:
    page, window = scene.page, scene.window
    window.get_by_role("button", name="Надіслати тест").click()
    expect(window).to_contain_text("Telegram прийняв повідомлення")
    expect(window).to_contain_text("Ви його отримали?")
    assert tg.wait("перевірка зв’язку")["chat"] == 55
    scene.shot("36-accepted")
    window.get_by_role("button", name="Ні", exact=True).click()
    expect(window).to_contain_text("Знайдіть чат із ботом")
    window.get_by_role("button", name="Надіслати ще раз").click()
    window.get_by_role("button", name="Так, отримав").click()
    expect(window).to_contain_text("Ви підтвердили отримання")

    # Nobody may command yet. The owner allows looking, then control, and takes it away.
    tg.take()
    tg.write(FARM, 55, "/status")
    assert "лише сповіщення" in tg.wait("Дозволити команди")["text"]
    choose(scene, "role-55", "Перегляд")
    allowed(scene, "view")
    tg.write(FARM, 55, "/topics")
    tg.wait("Тем немає")
    tg.write(FARM, 55, "/backup")
    tg.wait("лише переглядати")
    choose(scene, "role-55", "Керування")
    page.locator("dialog.confirm[open]").get_by_role("button", name="Дозволити").click()
    allowed(scene, "control")
    tg.write(FARM, 55, "/backup")
    yes = tg.wait("Створити резервну копію бази?")["buttons"][0]["callback_data"]
    tg.press(FARM, 900, yes)
    tg.press(FARM, 55, yes)
    assert "Створено factory_" in tg.wait("Створити резервну копію бази?")["text"]
    tg.press(FARM, 55, yes)
    page.wait_for_timeout(500)
    assert not [m for m in tg.take() if "Створено" in m["text"]], "one confirmation did two things"

    window.get_by_role("button", name="Додати людину").click()
    expect(window).to_contain_text("Нова людина")
    guest = window.get_by_role("link", name="Відкрити в Telegram").get_attribute("href").partition("start=")[2]
    tg.write(FARM, 66, "/start " + guest, "Ігор")
    expect(window).to_contain_text("Це та людина?")
    scene.shot("37-guest")
    window.get_by_role("button", name="Додати", exact=True).click()
    expect(window.locator(".line", has_text="Ігор")).to_contain_text("Перегляд")
    scene.shot("38-people")
    window.get_by_role("button", name="Забрати доступ").click()
    expect(window.locator(".line", has_text="Ігор")).to_have_count(0)
    tg.take()
    tg.write(FARM, 66, "/topics", "Ігор")
    page.wait_for_timeout(700)
    assert not tg.take(), "a person without a permission was answered"


def tuned(scene: Scene, tg: Telegram, folder: Path) -> None:
    page, window = scene.page, scene.window
    window.get_by_role("switch", name="Автопілот").click()
    expect(window.get_by_role("switch", name="Автопілот")).to_have_attribute("aria-checked", "false")
    window.get_by_role("switch", name="Щоденний звіт").click()
    expect(window.get_by_role("switch", name="Щоденний звіт")).to_have_attribute("aria-checked", "true")
    choose(scene, "hour", "08:00")
    choose(scene, "zone", "Токіо")
    expect(window).to_contain_text("Наступний:")
    for line in ("TELEGRAM_MUTED_EVENTS=autopilot", "TELEGRAM_DIGEST_ENABLED=true", "TELEGRAM_DIGEST_HOUR=8", "TELEGRAM_DIGEST_TZ=Asia/Tokyo"):
        for _ in range(50):
            if line in (folder / ".env").read_text("utf-8"):
                break
            page.wait_for_timeout(100)
        else:
            raise AssertionError(line)
    choose(scene, "quiet", "Лише важливі")
    expect(window.get_by_role("switch", name="Автопілот")).to_have_count(0)
    tg.take()
    window.get_by_role("button", name="Надіслати звіт зараз").click()
    expect(page.locator("#toasts")).to_contain_text("Telegram прийняв звіт")
    tg.wait("Звіт за добу")
    for theme, size in (("light", (1440, 900)), ("dark", (390, 844))):
        page.evaluate("t => { document.documentElement.dataset.theme = t; }", theme)
        page.set_viewport_size({"width": size[0], "height": size[1]})
        page.wait_for_timeout(600)  # colours change smoothly
        scene.shot(f"39-{theme}-{size[0]}")
    page.set_viewport_size({"width": 1440, "height": 900})


def part_link(root: Path, scene: Scene, tg: Telegram, texts: list) -> None:
    prepare(root, tg)
    with farm(root) as (url, lines):
        scene.url = url
        linked(scene, tg, root)
        confirmed(scene, tg)
        tuned(scene, tg, root)
        texts.append(scene.page.request.get(url + "api/telegram", headers=HEADERS).text())
    texts.append("".join(lines))
    with farm(root) as (url, lines):  # a restart keeps the connection, a new bot leaves it alone until the end
        scene.page.keyboard.press("Escape")
        scene.open(url)
        scene.card("telegram").get_by_role("button").first.click()
        window = scene.window
        expect(window).to_contain_text("Ви підтвердили отримання")
        window.get_by_role("button", name="Замінити ключ").click()
        key(scene, OTHER)
        expect(window).to_contain_text("Відкрийте @second_farm_bot у Telegram")
        window.get_by_role("button", name="Скасувати").click()
        expect(window).to_contain_text("@my_farm_bot")
        window.get_by_role("button", name="Від’єднати").click()
        scene.page.locator("dialog.confirm[open]").get_by_role("button", name="Від’єднати").click()
        expect(window.get_by_role("button", name="Створити бота")).to_be_visible()
        tg.take()
        tg.write(FARM, 55, "/topics")
        asked = len(tg.asked)
        scene.page.wait_for_timeout(1200)
        assert len(tg.asked) == asked and not tg.take(), "a removed bot is still used"
    texts.append("".join(lines))
    nowhere(root, texts, FARM.split(":")[1], OTHER.split(":")[1], HOOKED.split(":")[1])


def part_life(root: Path, scene: Scene, tg: Telegram, texts: list) -> None:
    """An old connection after the update, the report without a copy, a blocked bot and a second reader."""
    page, window = scene.page, scene.window
    prepare(root, tg, f"TELEGRAM_BOT_TOKEN={FARM}\nTELEGRAM_CHAT_ID=55\nTELEGRAM_QUIET_MODE=true\nTELEGRAM_DIGEST_HOUR=0")
    tg.write(FARM, 55, "/cleanup")
    with farm(root) as (url, _):
        tg.wait("Звіт за добу", 30)
        tg.wait("лише сповіщення")
        scene.open(url)
    with farm(root) as (url, _):
        scene.open(url)
        scene.card("telegram").get_by_role("button").first.click()
        expect(window).to_contain_text("Останній звіт надіслано")
        page.wait_for_timeout(1500)
        assert not tg.take(), "a restart repeated something"
        assert tg.most == 1, "two readers of one bot"

        tg.refuse["sendMessage"] = (403, "Forbidden: bot was blocked by the user")
        window.get_by_role("button", name="Надіслати тест").click()
        expect(window.locator(".callout").first).to_contain_text("Бота заблоковано")
        scene.shot("41-blocked")
        tg.refuse["sendMessage"] = "drop"
        window.get_by_role("button", name="Надіслати тест").click()
        expect(page.locator("#toasts")).to_contain_text("Повідомлення могло прийти")
        page.wait_for_timeout(500)
        assert len(tg.take()) == 1, "an unanswered message was sent twice"
        tg.refuse.clear()
        window.get_by_role("button", name="Надіслати тест").click()
        expect(window).to_contain_text("Ви його отримали?")
        expect(window.locator(".drawer-body")).not_to_contain_text("Бота заблоковано")

        tg.refuse["getUpdates"] = (409, "Conflict: terminated by other getUpdates request")
        expect(window).to_contain_text("вже читає інша програма", timeout=15000)
        scene.shot("42-conflict")
        tg.refuse.clear()
        window.get_by_role("button", name="Перевірити", exact=True).click()
        expect(window.locator(".drawer-body")).not_to_contain_text("вже читає інша програма", timeout=15000)

        # A key taken back in BotFather is told apart from a lost network.
        del tg.bots[FARM]
        window.get_by_role("button", name="Перевірити", exact=True).click()
        expect(window.locator(".badge").first).to_have_text("Ключ не діє")
        scene.shot("43-revoked")
    lost = root / "lost"
    lost.mkdir()
    tg.bots[FARM] = "my_farm_bot"
    tg.take()
    tg.refuse["sendMessage"] = "drop"
    prepare(lost, tg, f"TELEGRAM_BOT_TOKEN={FARM}\nTELEGRAM_CHAT_ID=55\nTELEGRAM_QUIET_MODE=true\nTELEGRAM_DIGEST_HOUR=0")
    with farm(lost) as (url, _):
        tg.wait("Звіт за добу", 30)
        page.wait_for_timeout(1000)
    tg.refuse.clear()
    with farm(lost) as (url, _):
        scene.page.keyboard.press("Escape")
        scene.open(url)
        scene.card("telegram").get_by_role("button").first.click()
        expect(window).to_contain_text("програма його не повторює")
        page.wait_for_timeout(1500)
        assert not tg.take(), "a report that may have arrived came again"


PARTS = {"link": part_link, "life": part_life}


def run(name: str, out: Path | None, faults: list) -> None:
    tg, texts = Telegram(), []
    try:
        with tempfile.TemporaryDirectory(ignore_cleanup_errors=True) as tmp, sync_playwright() as p:
            browser = p.chromium.launch(channel="msedge", headless=True)
            page = browser.new_page(viewport={"width": 1440, "height": 900}, locale="uk-UA")
            page.set_default_timeout(10000)
            errors = []
            page.on("pageerror", lambda e: errors.append(str(e)))
            scene = Scene(page, "", out)
            try:
                PARTS[name](Path(tmp), scene, tg, texts)
            except BaseException:
                if out:
                    page.screenshot(path=out / f"fault-{name}.png")
                raise
            errors = [e for e in errors if "Failed to fetch" not in e]
            assert not errors, errors
            browser.close()
        print("ok", name)
    except BaseException as fault:  # noqa: BLE001 - reported by the main thread
        faults.append((name, fault))


def main() -> None:
    args = sys.argv[1:]
    names = [a for a in args if a in PARTS] or list(PARTS)
    out = next((Path(a) for a in args if a not in PARTS), None)
    if out:
        out.mkdir(parents=True, exist_ok=True)
    faults = []
    threads = [threading.Thread(target=run, args=(name, out, faults)) for name in names]
    for t in threads:
        t.start()
    for t in threads:
        t.join()
    for name, fault in faults:
        print("FAIL", name, type(fault).__name__, str(fault)[:1500])
    sys.exit(bool(faults))


if __name__ == "__main__":
    main()
