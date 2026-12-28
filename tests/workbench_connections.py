"""Connections in a clean profile: enter, check, refuse, replace, restart and disconnect a key in the real program.

    adapters/publisher/camoufox_browser/.venv/Scripts/python.exe -X utf8 tests/workbench_connections.py [folder for pictures] [keys] [vault] [studio]

A local service stands for the model and writes down the key of every request, so the test knows which key was really
used. Nothing leaves the machine and no real key is needed.
"""

import re
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

from playwright.sync_api import expect, sync_playwright
from workbench_farm import BASE, HEADERS, seed_full
from workbench_service import (
    FIRST,
    MODEL,
    SECOND,
    THIRD,
    WRONG,
    Scene,
    Service,
    farm,
    nowhere,
)
from workbench_studio_farm import enrich


def scenario(scene: Scene, service: Service, root: Path) -> None:
    page, window = scene.page, scene.window
    scene.open()
    expect(scene.view.locator(".check-card[data-status=FAIL]")).to_have_count(0)
    expect(scene.card()).to_contain_text("Потрібно підключити")
    scene.shot("01-clean")

    scene.card().get_by_role("button").first.click()
    for word in ("Що дає", "Чи потрібно", "Що отримує сервіс", "Хто платить"):
        expect(window).to_contain_text(word)
    expect(window.get_by_role("link", name="Де отримати ключ")).to_have_attribute("href", "https://aistudio.google.com/apikey")
    expect(window.get_by_text("LLM_API_KEY")).to_be_hidden()
    scene.shot("02-window")

    # Another service, a wrong key: nothing is stored and the reason is clear.
    window.locator(".ui-select-btn").first.click()
    page.locator(".ui-select-menu button", has_text="OpenAI або сумісний").click()
    expect(window.get_by_role("link", name="Де отримати ключ")).to_have_attribute("href", "https://platform.openai.com/api-keys")
    window.locator("[name=LLM_MODEL]").fill(MODEL)
    window.get_by_text("Додаткові налаштування").click()
    expect(window.get_by_text("LLM_API_KEY")).to_be_visible()
    window.locator("[name=LLM_BASE_URL]").fill(service.address)
    before = (root / ".env").read_bytes()
    scene.enter(WRONG)
    expect(window.locator(".int-trouble")).to_contain_text("не приймає цей ключ")
    assert service.take() == [("models", WRONG)]
    assert (root / ".env").read_bytes() == before and not (root / ".env.vault").exists()
    scene.shot("03-wrong")

    scene.enter(FIRST)
    expect(window.locator(".badge").first).to_have_text("Підключено")
    expect(window.get_by_role("button", name="Від’єднати")).to_be_visible()
    expect(window.locator("[name=LLM_API_KEY]")).to_have_value("")
    scene.shot("04-connected")
    page.keyboard.press("Escape")
    expect(scene.card()).to_contain_text("Підключено")
    expect(scene.card().get_by_role("button").first).to_be_focused()
    service.take()
    assert scene.test_model() and service.take() == [("completions", FIRST)]


def replaced(scene: Scene, service: Service) -> None:
    """A refused replacement leaves the old key at work, an accepted one takes its place at once."""
    window = scene.window
    scene.open()
    expect(scene.card()).to_contain_text("Підключено")
    service.take()
    assert scene.test_model() and service.take() == [("completions", FIRST)], "the key did not survive a restart"
    scene.card().get_by_role("button").first.click()
    scene.enter(WRONG)
    expect(window.locator(".int-trouble")).to_contain_text("Попереднє підключення працює далі")
    scene.shot("05-refused")
    service.take()
    assert scene.test_model() and service.take() == [("completions", FIRST)]

    scene.enter(SECOND)
    expect(window.locator(".int-trouble")).to_be_empty()
    expect(window.locator("[name=LLM_API_KEY]")).to_have_value("")
    service.take()
    assert scene.test_model() and service.take() == [("completions", SECOND)]

    # No answer says nothing about the key: the owner may keep it and check later.
    service.down = True
    scene.enter(THIRD)
    expect(window.locator(".int-trouble")).to_contain_text("тимчасово не працює")
    window.get_by_role("button", name="Зберегти без перевірки").click()
    expect(window.locator(".badge").first).to_have_text("Немає зв’язку")
    scene.shot("06-offline")
    service.down = False
    window.get_by_role("button", name="Перевірити").click()
    expect(window.locator(".badge").first).to_have_text("Підключено")
    service.take()
    assert scene.test_model() and service.take() == [("completions", THIRD)]


def disconnected(scene: Scene, service: Service) -> None:
    window = scene.window
    window.get_by_role("button", name="Від’єднати").click()
    confirm = scene.page.locator("dialog.confirm[open]")
    expect(confirm).to_contain_text("більше не звертатиметься")
    confirm.get_by_role("button", name="Від’єднати").click()
    expect(window.locator(".badge").first).to_have_text("Потрібно підключити")
    service.take()
    assert not scene.test_model() and service.take() == [], "a removed key was used"
    scene.page.keyboard.press("Escape")
    expect(scene.card()).to_contain_text("Потрібно підключити")


def protected(scene: Scene, service: Service, root: Path) -> None:
    """Keys typed into the file by hand: moved after a question, used from the storage, brought back and moved again."""
    page, panel = scene.page, scene.view.locator(".vault-panel")
    scene.open()
    assert panel.evaluate("e => e.parentElement.firstElementChild === e"), "the open key is not the first thing on the page"
    expect(panel).to_contain_text("1 ключ лежить відкритим текстом")
    scene.shot("11-open-key")
    panel.get_by_role("button", name="Захистити ключі").click()
    expect(panel).to_contain_text("Ключі зашифровано")
    assert panel.evaluate("e => e.parentElement.lastElementChild === e")
    for name in (".env", ".env.bak", ".env.vault"):
        assert FIRST.encode() not in (root / name).read_bytes(), name
    assert "# my note" in (root / ".env").read_text("utf-8"), "a line of the owner was lost"
    service.take()
    assert scene.test_model() and service.take() == [("completions", FIRST)]
    panel.scroll_into_view_if_needed()
    scene.shot("12-protected")

    panel.get_by_text("Повернення до відкритого файла").click()
    panel.get_by_role("button", name="Повернути ключі у файл").click()
    page.locator("dialog.confirm[open]").get_by_role("button", name="Повернути").click()
    expect(panel).to_contain_text("лежить відкритим текстом")
    assert FIRST in (root / ".env").read_text("utf-8") and not (root / ".env.vault").exists()
    assert scene.test_model()
    panel.get_by_role("button", name="Захистити ключі").click()
    expect(panel).to_contain_text("Ключі зашифровано")

    # A storage that cannot be opened: nothing is lost silently and the owner can begin again.
    vault = root / ".env.vault"
    raw = bytearray(vault.read_bytes())
    raw[len(raw) // 2] ^= 0xFF
    vault.write_bytes(raw)
    page.reload()
    expect(panel.locator(".callout.bad")).to_be_visible()
    service.take()
    assert not scene.test_model() and service.take() == []
    scene.shot("13-closed")
    panel.get_by_role("button", name="Ввести ключі заново").click()
    page.locator("dialog.confirm[open]").get_by_role("button", name="Почати заново").click()
    expect(panel).to_contain_text("Ключів ще немає")
    scene.card().get_by_role("button").first.click()
    scene.enter(SECOND)
    expect(scene.window.locator(".badge").first).to_have_text("Підключено")
    page.keyboard.press("Escape")
    service.take()
    assert scene.test_model() and service.take() == [("completions", SECOND)]

    # A proxy is a connection too. This one does not answer, so it is not stored.
    scene.view.get_by_role("button", name="Додати проксі").click()
    scene.window.locator("[name=label]").fill("us 1")
    scene.window.locator("[name=address]").fill(f"socks5://user:{WRONG}@127.0.0.1:9")
    scene.shot("14-proxy")
    scene.window.get_by_role("button", name="Підключити").click()
    expect(page.locator("#toasts")).to_contain_text("Проксі не відповідає")
    page.keyboard.press("Escape")
    expect(scene.view.locator("[data-key=proxies]")).to_contain_text("Ще немає жодного")
    for theme, size in (("light", (1440, 900)), ("dark", (390, 844))):
        page.evaluate("t => { document.documentElement.dataset.theme = t; }", theme)
        page.set_viewport_size({"width": size[0], "height": size[1]})
        scene.shot(f"15-{theme}-{size[0]}")
        scene.card().get_by_role("button").first.click()
        scene.window.locator("[name=LLM_API_KEY]").wait_for()
        scene.shot(f"16-window-{theme}-{size[0]}")
        page.keyboard.press("Escape")


def studio(scene: Scene, service: Service) -> None:
    """An error of a studio leads to its connection and back to the unfinished work."""
    page, window = scene.page, scene.window
    page.goto(scene.url)
    page.locator(".node").first.wait_for()
    brand = page.request.get(scene.url + "api/brands", headers=HEADERS).json()[0]["id"]
    page.evaluate("async b => { await FW.load('brands'); FW.openNodeStudio({ type: 'script', brand: b }); }", brand)
    desk = page.locator("dialog.node-studio[open]")
    desk.locator(".ns-settings .ns-group").first.wait_for()
    toggle = desk.locator(".ns-settings [role=switch]").first
    was = toggle.get_attribute("aria-checked")
    toggle.click()
    expect(desk.locator(".ns-state")).to_contain_text("незбережені")
    order = desk.get_by_role("button", name=re.compile("Згенерувати"))
    order.click()
    failure = desk.locator(".callout.bad", has_text="Сценарій не написано")
    expect(failure).to_be_visible()
    scene.shot("21-studio-error", studio=True)
    failure.get_by_role("button", name="Відкрити підключення").click()
    window.locator("[name=LLM_API_KEY]").wait_for()
    window.locator(".ui-select-btn").first.click()
    page.locator(".ui-select-menu button", has_text="OpenAI або сумісний").click()
    window.locator("[name=LLM_MODEL]").fill(MODEL)
    window.get_by_text("Додаткові налаштування").click()
    window.locator("[name=LLM_BASE_URL]").fill(service.address)
    scene.enter(FIRST)
    expect(window.locator(".badge").first).to_have_text("Підключено")
    scene.shot("22-studio-window", studio=True)
    page.keyboard.press("Escape")
    expect(window).to_have_count(0)
    expect(desk).to_be_visible()
    expect(desk.locator(".ns-state")).to_contain_text("незбережені")
    assert toggle.get_attribute("aria-checked") != was, "the unsaved setting was lost"
    service.take()
    order.click()
    page.wait_for_timeout(200)
    for _ in range(50):
        if any(call == ("completions", FIRST) for call in service.seen):
            break
        page.wait_for_timeout(200)
    assert set(service.take()) == {("completions", FIRST)}, "the ordered text did not use the new key"
    scene.shot("23-studio-back", studio=True)


def blank(root: Path, extra: str = "") -> None:
    for part in ("config", "data/assets/fonts"):
        shutil.copytree(BASE / part, root / part)
    (root / ".env").write_bytes((BASE / ".env.example").read_bytes() + extra.encode())


def part_keys(root: Path, scene: Scene, service: Service, texts: list) -> None:
    blank(root)
    with farm(root) as (url, lines):
        scene.url = url
        scenario(scene, service, root)
    texts.append("".join(lines))
    nowhere(root, texts, WRONG, FIRST)
    with farm(root) as (url, lines):
        scene.url = url
        replaced(scene, service)
        disconnected(scene, service)
        reply = scene.page.request.post(url + "api/backup", data={}, headers=HEADERS)
        assert reply.ok, reply.text()
        for path in ("diagnostics", "integrations", "doctor", "info"):
            texts.append(scene.page.request.get(url + "api/" + path, headers=HEADERS).text())
    texts.append("".join(lines))
    with farm(root) as (url, lines):
        scene.open(url)
        expect(scene.card()).to_contain_text("Потрібно підключити")
    nowhere(root, texts, WRONG, FIRST, SECOND, THIRD)


def part_vault(root: Path, scene: Scene, service: Service, texts: list) -> None:
    blank(root)
    env = (root / ".env").read_text("utf-8")
    for key, value in (("LLM_PROVIDER", "openai"), ("LLM_API_KEY", FIRST), ("LLM_MODEL", MODEL), ("LLM_BASE_URL", service.address)):
        env = re.sub(rf"(?m)^{key}=.*$", f"{key}={value}", env) if re.search(rf"(?m)^{key}=", env) else env + f"\n{key}={value}"
    env += "\n# my note\n"
    for name in (".env", ".env.bak"):
        (root / name).write_text(env, "utf-8")
    with farm(root) as (url, lines):
        scene.url = url
        protected(scene, service, root)
    texts.append("".join(lines))
    nowhere(root, texts, WRONG, FIRST, SECOND)


def part_studio(root: Path, scene: Scene, service: Service, texts: list) -> None:
    blank(root)
    for name in ("adapters", "tools"):
        import _winapi

        _winapi.CreateJunction(str(BASE / name), str(root / name))
    try:
        with farm(root) as (url, lines):
            scene.url = url
            client = scene.page.context.request
            seed_full(root, client, url)
            enrich(root)
            studio(scene, service)
        texts.append("".join(lines))
    finally:
        for name in ("adapters", "tools"):
            (root / name).rmdir()  # only the link
    nowhere(root, texts, FIRST)


PARTS = {"keys": part_keys, "vault": part_vault, "studio": part_studio}


def run(name: str, out: Path | None, parts: dict = PARTS) -> None:
    service, texts, errors = Service(), [], []
    with tempfile.TemporaryDirectory(prefix="farm-connect-", ignore_cleanup_errors=True) as folder, sync_playwright() as p:
        browser = p.chromium.launch(channel="msedge", headless=True)
        page = browser.new_context(viewport={"width": 1440, "height": 900}, locale="uk-UA").new_page()
        page.set_default_timeout(8000)
        page.on("pageerror", lambda e: errors.append(str(e)))
        page.on("request", lambda r: errors.append(("external", r.url)) if not re.match(r"(blob:)?http://127\.0\.0\.1:", r.url) else None)
        # Every answer and every live event the window receives.
        page.expose_function("remember", lambda text: texts.append(text))
        page.add_init_script("""
            const ask = window.fetch;
            window.fetch = async (...args) => { const r = await ask(...args); r.clone().text().then(window.remember, () => {}); return r; };
            const Live = window.EventSource;
            window.EventSource = class extends Live { constructor(...args) { super(...args); this.addEventListener('message', e => window.remember(String(e.data))); } };
        """)
        try:
            parts[name](Path(folder), Scene(page, "", out), service, texts)
        except Exception:
            if out:
                page.screenshot(path=out / f"failed-{name}.png")
            raise
        assert len(texts) > 10, "the answers were not recorded"
        browser.close()
    assert not errors, errors
    print(f"Connections · {name}: OK, {len(texts)} answers without a key", flush=True)


def main(parts: dict = PARTS, script: str = __file__) -> None:
    args = [a for a in sys.argv[1:] if a not in parts]
    out = Path(args[0]).resolve() if args else None
    if out:
        out.mkdir(parents=True, exist_ok=True)
    if chosen := [a for a in sys.argv[1:] if a in parts]:
        for name in chosen:
            run(name, out, parts)
        return
    jobs = [subprocess.Popen([sys.executable, "-X", "utf8", script, *args, name]) for name in parts]
    codes = [p.wait() for p in jobs]
    if any(codes):
        sys.exit("connections failed")


if __name__ == "__main__":
    main()
