"""The programs of this computer in a clean profile: search, a window for a file, a check before saving and repair.

    adapters/publisher/camoufox_browser/.venv/Scripts/python.exe -X utf8 tests/workbench_programs.py [folder for pictures]

The programs are the real ones from tools/. Only their versions are asked. The window of Windows is answered inside the
browser, no phone, proxy or video card is used. A build named by FACTORY_TEST_EXE has to lie in bin/: the programs are
searched next to it.
"""

import tempfile
from pathlib import Path

from playwright.sync_api import expect
from workbench_connections import blank, main
from workbench_service import Scene, Service, farm
from workbench_services import answer, choose, stored

TOOLS = Path(__file__).resolve().parents[1] / "tools"


def save(scene: Scene) -> None:
    """The button is also switched off while the core checks a program, so the reply itself is awaited."""
    with scene.page.expect_response(lambda r: r.url.endswith("/api/integrations") and r.request.method == "POST") as reply:
        scene.window.locator("button[type=submit]").click()
    assert reply.value.ok, reply.value.text()


def program(scene: Scene, name: str) -> None:
    scene.page.locator(f"#view-system [data-check='{name}'] button").first.click()
    scene.window.locator(".int-form").wait_for()


def leave(scene: Scene) -> None:
    """A choice the core has refused is still not saved, so Escape asks first."""
    scene.page.keyboard.press("Escape")
    scene.page.get_by_role("dialog", name="Закрити без збереження?").locator("footer").get_by_role("button", name="Закрити", exact=True).click()
    expect(scene.window).to_have_count(0)


def part_programs(root: Path, scene: Scene, service: Service, texts: list) -> None:
    page, window = scene.page, scene.page.locator("dialog.module-detail[open]")
    scene.window = window
    blank(root)
    with tempfile.TemporaryDirectory(prefix="farm-copies-", ignore_cleanup_errors=True) as place, farm(root) as (url, _):
        scene.open(url)
        page.goto(url + "#system/components")
        trial = page.locator(".module-groups > *", has=page.get_by_role("heading", name="Експериментальне"))
        expect(trial.locator("[data-check='whisper:vulkan']")).to_be_visible(timeout=20000)

        # The wrong program is refused and nothing is written.
        program(scene, "adb")
        expect(window).to_contain_text("Лише якщо публікуєте з телефонів")
        expect(window.get_by_role("link", name="Завантажити Platform-Tools")).to_have_attribute("href", "https://developer.android.com/tools/releases/platform-tools")
        scrcpy, adb = str(TOOLS / "scrcpy" / "scrcpy.exe"), str(TOOLS / "platform-tools" / "adb.exe")
        page.route("**/api/integrations/pick", lambda route: route.fulfill(json={"field": "ADB_PATH", "path": scrcpy}))
        window.get_by_role("button", name="Вибрати файл").click()
        expect(window.locator("[name=ADB_PATH]")).to_have_value(scrcpy)
        scene.shot("71-adb-picked")
        window.locator("button[type=submit]").click()
        expect(window.locator(".int-trouble")).to_contain_text("Потрібен adb.exe")
        assert not stored(root, "ADB_PATH")

        # A closed window of Windows changes nothing, the search offers what is on this computer.
        page.unroute("**/api/integrations/pick")
        page.route("**/api/integrations/pick", lambda route: route.fulfill(json={"field": "ADB_PATH", "path": ""}))
        window.get_by_role("button", name="Вибрати файл").click()
        expect(window.locator("[name=ADB_PATH]")).to_have_value(scrcpy)
        page.unroute("**/api/integrations/pick")
        window.locator("[name=ADB_PATH]").fill("")
        with page.expect_response("**/api/integrations/options") as reply:
            window.get_by_role("button", name="Знайти на комп’ютері").click()
        assert reply.value.ok, reply.value.text()
        if len(reply.value.json()["options"]) > 1:  # a single find is written at once, several open the list
            page.locator("[role=option]", has_text=adb).first.click()
        expect(window.locator("[name=ADB_PATH]")).to_have_value(adb)
        save(scene)
        expect(window.locator(".badge").first).to_contain_text("Готово")
        assert stored(root, "ADB_PATH") == adb, stored(root, "ADB_PATH")
        scene.shot("72-adb-ready")
        window.locator("[name=ADB_PATH]").fill("")
        save(scene)
        assert not stored(root, "ADB_PATH")
        page.keyboard.press("Escape")

        # The program disappears after it was saved: the card says so and offers a repair, not a lower protection.
        page.route("**/api/doctor?check=singbox", lambda route: route.fulfill(json={"check": {"name": "singbox", "status": "WARN",
                   "detail": "Windows або антивірус не дозволяє запустити файл. Не вимикайте захист", "required": False}}))
        program(scene, "singbox")
        window.get_by_role("button", name="Перевірити").click()
        expect(window.locator(".callout")).to_contain_text("не вимикайте захист")
        scene.shot("73-singbox-blocked")
        page.unroute("**/api/doctor?check=singbox")
        window.get_by_role("button", name="Перевірити").click()
        expect(window.locator(".callout")).to_have_count(0)
        page.keyboard.press("Escape")

        # An experimental engine cannot be switched on without its parts.
        program(scene, "whisper:vulkan")
        expect(window).to_contain_text("Експериментально")
        choose(scene, "WHISPER_BACKEND", "На відеокарті")
        window.locator("button[type=submit]").click()
        expect(window.locator(".int-trouble")).to_contain_text("звичайний рушій")
        assert "vulkan" not in stored(root, "WHISPER_BACKEND")
        scene.shot("74-whisper")
        leave(scene)

        program(scene, "gpu")
        choose(scene, "HARDWARE_DEVICE", "Процесор")
        save(scene)
        assert stored(root, "HARDWARE_DEVICE") == "cpu"
        scene.shot("75-gpu")
        page.keyboard.press("Escape")

        page.goto(url + "#system/storage")
        page.get_by_role("button", name="Змінити", exact=True).click()
        window.locator("[name=DISK_MIN_FREE_GB]").fill("0")
        window.locator("button[type=submit]").click()
        expect(window.locator(".int-trouble")).not_to_be_empty()
        window.locator("[name=DISK_MIN_FREE_GB]").fill("20")
        save(scene)
        assert stored(root, "DISK_MIN_FREE_GB") == "20"
        scene.shot("76-disk")
        page.keyboard.press("Escape")

        # The helper for YouTube is found by its own answer, the folder for copies is chosen in a window.
        page.goto(url + "#system/integrations")
        answer(page, "integrations/options", 200, {"field": "YTDLP_POT_PROVIDER_URL", "detail": "",
               "options": [{"value": "http://127.0.0.1:4416", "label": "http://127.0.0.1:4416", "note": "Версія 1.2.2"}]})
        scene.card("bgutil:pot").get_by_role("button").first.click()
        window.get_by_role("button", name="Знайти помічника").click()
        expect(window.locator("[name=YTDLP_POT_PROVIDER_URL]")).to_have_value("http://127.0.0.1:4416")
        window.locator("button[type=submit]").click()
        expect(window.locator(".int-trouble")).to_contain_text("не відповідає")
        scene.shot("77-helper")
        leave(scene)
        page.route("**/api/integrations/pick", lambda route: route.fulfill(json={"field": "BACKUP_COPY_DIR", "path": place}))
        scene.card("backup:copy").get_by_role("button").first.click()
        window.get_by_role("button", name="Вибрати папку").click()
        save(scene)
        expect(window.locator(".badge").first).to_contain_text("Підключено")
        page.unroute("**/api/integrations/pick")
        page.keyboard.press("Escape")


if __name__ == "__main__":
    main({"programs": part_programs}, __file__)
