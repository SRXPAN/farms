"""Buttons, keys, links and explanations found by the click audit of 29.12.2026, each pressed and compared with its effect.

    adapters/publisher/camoufox_browser/.venv/Scripts/python.exe -X utf8 tests/workbench_ux_controls.py [check ...]

The farm is the temporary one of workbench_studio_farm.py, FACTORY_TEST_EXE picks the build. Nothing leaves this computer:
links are read and caught in the browser, keys are invented and never sent.
"""

import socket
import sys
import tempfile
import threading
import traceback
from contextlib import contextmanager
from pathlib import Path

from playwright.sync_api import Error, Page, expect, sync_playwright
from workbench_connections import blank, farm
from workbench_farm import BASE, EXE
from workbench_studio_farm import serve
from workbench_ux_studios import NODES, Gate

SECRET = "invented-value-7f3a"
SERVICES = ["llm", "stocks:pexels", "stocks:pixabay", "art:fal", "research", "tracker", "meta:instagram", "meta:threads",
            "healthchecks", "backup:restic", "backup:sync"]
FIELDS = {"LLM_API_KEY", "PEXELS_API_KEY", "PIXABAY_API_KEY", "FAL_API_KEY", "TRACKER_PULL_TOKEN", "TRACKER_SIGNING_SECRET", "META_ACCESS_TOKEN",
          "THREADS_ACCESS_TOKEN", "RESEARCH_CONTACT", "HEALTHCHECKS_BACKUP_URL", "HEALTHCHECKS_CYCLE_URL", "RESTIC_REPOSITORY", "BACKUP_SYNC_CMD"}
LINKS = {  # address -> a word that its button has to say
    "https://aistudio.google.com/apikey": "ключ", "https://platform.openai.com/api-keys": "ключ", "https://lmstudio.ai/download": "для Windows",
    "https://ollama.com/download/windows": "для Windows", "https://developers.facebook.com/apps/": "Meta", "https://www.pexels.com/api/": "ключ",
    "https://commons.wikimedia.org/wiki/Commons:Reusing_content_outside_Wikimedia": "Умови", "https://pixabay.com/api/docs/": "ключ",
    "https://fal.ai/dashboard/keys": "ключ", "https://github.com/Brainicism/bgutil-ytdlp-pot-provider": "помічник",
    "https://developers.cloudflare.com/workers/get-started/guide/": "Worker", "https://healthchecks.io/": "Healthchecks",
    "https://github.com/restic/restic/releases/latest": "restic", "https://developer.android.com/tools/releases/platform-tools": "Platform-Tools",
    "https://github.com/Genymobile/scrcpy/releases/latest": "scrcpy", "https://github.com/SagerNet/sing-box/releases/latest": "sing-box",
    "https://github.com/ggml-org/whisper.cpp": "whisper.cpp", "https://t.me/BotFather": "BotFather"}
PANEL = "dialog.drawer[open]"
CHECKS, FREE = [], set()


def check(fn):
    CHECKS.append(fn)
    return fn


def free(fn):
    """This one runs in an empty farm where no variable of Windows holds the model service."""
    FREE.add(fn)
    return check(fn)


def go(page: Page, url: str, route: str, mode: str = "pro", size: tuple[int, int] = (1366, 768)) -> None:
    page.set_viewport_size({"width": size[0], "height": size[1]})
    page.goto(url + "#" + route)
    page.evaluate("m => FW.uxMode.set(m)", mode)
    page.reload()
    page.locator(f"#view-{route.split('/')[0]}:not([aria-busy])").wait_for()
    if route == "canvas":
        page.locator(NODES).first.wait_for()


def service(page: Page, name: str):
    page.evaluate("name => { FW.integrationsForm.open(name, name); }", name)
    page.locator(f"{PANEL} .int-inline-host").wait_for()
    expect(page.locator(f"{PANEL} .skeleton")).to_have_count(0)
    return page.locator(PANEL)


@check
def run_buttons_keep_their_size(page: Page, url: str) -> None:
    """32 px at any scale, and 9 px beside the centre it is still the same button."""
    for size in ((1366, 768), (1100, 720), (960, 600)):
        go(page, url, "canvas", size=size)
        page.get_by_role("button", name="Вмістити все", exact=True).last.click()
        page.wait_for_timeout(500)
        small = page.evaluate("""() => [...document.querySelectorAll('.world .node-run')].flatMap(b => {
          const r = b.getBoundingClientRect(), x = r.x + r.width / 2, y = r.y + r.height / 2;
          const own = [[0, 0], [-9, 0], [9, 0], [0, -9], [0, 9]].every(([dx, dy]) => b.contains(document.elementFromPoint(x + dx, y + dy)));
          return r.width >= 31.5 && r.height >= 31.5 && own ? [] : [b.closest('.node').dataset.node + ' ' + r.width + 'x' + r.height + ' ' + own]; })""")
        assert not small, (size, small)
    asked = []
    page.route("**/api/studio/qc-check", lambda r: (asked.append(r.request.post_data_json), r.fulfill(json={"ok": True})))
    box = page.locator(".node[data-node=qc] .node-run").bounding_box()
    page.mouse.click(box["x"] + box["width"] / 2 - 9, box["y"] + box["height"] / 2)
    expect(page.locator(".toast")).to_contain_text("Перевірено:")
    assert len(asked) == 1 and asked[0]["variant_id"] and asked[0]["brand_id"], ("the press reached another control or named no video", asked)
    # Nearer the settings of the card in use stand beside, narrow enough to leave its name to a press.
    while page.locator(".world.tiny").count():
        page.get_by_role("button", name="Збільшити").last.click()
        page.wait_for_timeout(300)
    key = page.evaluate("""() => { const far = n => { const r = n.getBoundingClientRect(); return Math.hypot(r.x + r.width / 2 - innerWidth / 2, r.y + r.height / 2 - innerHeight / 2); };
      return [...document.querySelectorAll('.world .node:has(.node-run):has(.node-gear)')].sort((a, b) => far(a) - far(b))[0].dataset.node; }""")
    card = page.locator(f".node[data-node='{key}']")
    card.hover()
    gear, run, name = (card.locator(q).bounding_box() for q in (".node-gear", ".node-run", ".node-text strong"))
    assert gear["width"] >= 23.5 and gear["x"] + gear["width"] <= run["x"] + 0.5, (gear, run)
    assert name["x"] + name["width"] / 2 < gear["x"], (key, name, gear)
    page.mouse.click(gear["x"] + gear["width"] / 2 + 6, gear["y"] + gear["height"] / 2)
    expect(page.locator("dialog.node-studio[open]")).to_be_visible()
    page.evaluate("FW.closeAll()")
    assert len(asked) == 1, "the settings started the work"
    page.unroute("**/api/studio/qc-check")


@check
def an_hour_is_chosen_without_aiming(page: Page, url: str) -> None:
    """A cell is at least 24 px, the chosen hours stand in words and the server keeps exactly them."""
    for size in ((1366, 768), (960, 600), (390, 844)):
        go(page, url, "canvas", size=size)
        channel = page.evaluate("FW.data.accounts.find(a => a.publish_mode === 'camoufox').id")
        page.evaluate("id => { FW.openNodeStudio({type: 'channel', id}); }", channel)
        cell = page.locator(".sd-cell[aria-label='Вт 07:00']")
        cell.scroll_into_view_if_needed()
        box = cell.bounding_box()
        assert box["width"] >= 24 and box["height"] >= 24, (size, box)
    page.get_by_role("button", name="Очистити", exact=True).click()
    cell.scroll_into_view_if_needed()
    box = cell.bounding_box()
    page.mouse.click(box["x"] + box["width"] / 2 + 9, box["y"] + box["height"] / 2 + 6)
    expect(cell).to_have_attribute("aria-pressed", "true")
    expect(page.locator(".sd-week-note")).to_contain_text("Вт 07:00–08:00 · 1 год на тиждень")
    cell.press("ArrowDown")
    page.keyboard.press("Space")
    page.keyboard.press("ArrowRight")
    page.keyboard.press("Space")
    expect(page.locator(".sd-week-note")).to_contain_text("Вт 07:00–09:00, Ср 08:00–09:00 · 3 год на тиждень")
    page.keyboard.press("Control+s")
    expect(page.locator(".ns-state")).to_have_attribute("data-state", "saved")
    kept = page.evaluate("async id => (await FW.get('studio/node?type=channel&id=' + id)).settings.week_mask", channel)
    assert [i for i, v in enumerate(kept) if v == "1"] == [31, 32, 56], kept


@free
def a_key_stays_with_its_service(page: Page, url: str) -> None:
    """The word typed for one service is neither shown nor sent after the choice of another."""
    sent = []
    go(page, url, "system/integrations")
    page.route("**/api/integrations/options", lambda r: (sent.append(r.request.post_data_json), r.fulfill(status=422, json={"error": "відмова", "kind": "bad_key"})))
    panel = service(page, "llm")
    key = panel.locator("[name=LLM_API_KEY]")

    def choose(name: str) -> None:
        panel.locator(".field:has([name=LLM_PROVIDER]) .ui-select-btn").click()
        page.locator(".ui-select-opt", has_text=name).click()

    choose("Google Gemini")
    for other in ("OpenAI", "LM Studio", "Ollama"):
        key.fill(SECRET)
        panel.get_by_role("button", name="Показати значення").click()
        expect(key).to_have_attribute("type", "text")
        choose(other)
        expect(page.locator(".toast").last).to_contain_text("Введений ключ стерто")
        expect(key).to_have_value("")
        expect(key).to_have_attribute("type", "password")
        if other == "OpenAI":
            panel.get_by_role("button", name="Показати моделі").click()
            expect(panel.locator(".int-trouble")).to_contain_text("ідмова")
        choose("Google Gemini")
        expect(key).to_have_value("")
        expect(key).to_have_attribute("type", "password")
    assert sent and SECRET not in str(sent), sent
    page.unroute("**/api/integrations/options")
    # A typed key is not lost by Escape without a question.
    key.press_sequentially(SECRET)
    page.keyboard.press("Escape")
    ask = page.get_by_role("dialog", name="Закрити без збереження?")
    ask.get_by_role("button", name="Скасувати").click()
    expect(key).to_have_value(SECRET)
    page.keyboard.press("Escape")
    # A message is drawn outside of the question. Its cross closes the message alone.
    page.evaluate("FW.toast('Перевірка', 'warn')")
    page.locator(".toast", has_text="Перевірка").get_by_role("button").click()
    expect(ask).to_have_count(1)
    ask.locator("footer").get_by_role("button", name="Закрити", exact=True).click()
    expect(panel).to_have_count(0)


@free
def secret_fields_are_hidden(page: Page, url: str) -> None:
    """Every secret is asked as a password, the eye shows only what is typed now, a new window starts empty."""
    go(page, url, "system/integrations")
    seen = set()
    for name in SERVICES:
        for fill in (True, False):
            panel = service(page, name)
            for more in panel.locator("details:not([open]) > summary").all()[::-1]:
                more.click()
            fields = panel.locator(".int-secret-wrap input")
            assert fields.count(), name
            for field in fields.all():
                expect(field).to_have_attribute("type", "password")
                expect(field).to_have_value("")
                if fill:
                    seen.add(field.get_attribute("name"))
                    field.fill(SECRET)
                    eye = field.locator("xpath=following-sibling::button")
                    eye.click()
                    expect(field).to_have_attribute("type", "text")
                    expect(eye).to_have_attribute("aria-label", "Сховати значення")
                    eye.click()
                    expect(field).to_have_attribute("type", "password")
            page.evaluate("FW.closeAll()")
    page.evaluate("FW.integrationsForm.addProxy()")
    expect(page.locator(f"{PANEL} [name=address]")).to_have_attribute("type", "password")
    page.evaluate("FW.closeAll(); FW.telegram.open('Telegram')")
    page.locator(PANEL).wait_for()
    token = page.evaluate("async () => (await FW.get('integrations?check=telegram')).fields.find(f => f.key === 'TELEGRAM_BOT_TOKEN')")
    assert token["secret"] and not token["value"], token
    assert seen == FIELDS, seen ^ FIELDS
    page.evaluate("FW.closeAll()")


@free
def links_lead_where_they_say(page: Page, url: str) -> None:
    """Each address is opened by a click in a new window. The request is caught, so no site is visited."""
    go(page, url, "system/integrations")
    page.context.route("https://**/*", lambda r: r.fulfill(body="caught", content_type="text/html"))
    found = {}
    names = [*SERVICES, "stocks:commons", "bgutil:pot", "adb", "scrcpy", "singbox", "whisper:vulkan"]

    def press() -> None:
        for more in page.locator(f"{PANEL} details:not([open]) > summary").all()[::-1]:
            more.click()
        for link in page.locator(f"{PANEL} a[target=_blank]").all():
            href = link.get_attribute("href")
            if href in found or not href.startswith("https://"):
                continue
            assert "noopener" in link.get_attribute("rel"), href
            with page.context.expect_page() as opened:
                link.click()
            opened.value.wait_for_load_state()
            assert opened.value.url.rstrip("/") == href.rstrip("/"), (opened.value.url, href)
            opened.value.close()
            found[href] = link.inner_text()

    for name in names:
        if name in ("adb", "scrcpy", "singbox", "whisper:vulkan"):
            page.evaluate("name => FW.openSystemTab(name === 'singbox' ? 'storage' : 'components', name)", name)
            page.evaluate("name => { FW.sys.details(name, {form: true}); }", name)
            page.locator(PANEL).wait_for()
            page.wait_for_timeout(500)
        else:
            panel = service(page, name)
        press()
        if name == "llm":
            for other in ("OpenAI", "LM Studio", "Ollama", "Google Gemini"):
                panel.locator(".field:has([name=LLM_PROVIDER]) .ui-select-btn").click()
                page.locator(".ui-select-opt", has_text=other).click()
                press()
        page.evaluate("FW.closeAll()")
    page.evaluate("FW.telegram.open('Telegram')")
    page.locator(PANEL).locator("button", has_text="Створити бота").first.click()
    press()
    page.evaluate("FW.closeAll()")
    page.context.unroute("https://**/*")
    assert set(LINKS) <= set(found), set(LINKS) - set(found)
    wrong = {h: t for h, t in found.items() if h in LINKS and LINKS[h].lower() not in t.lower()}
    assert not wrong, wrong


@check
def characters_open_the_characters(page: Page, url: str) -> None:
    """The place of the simple mode opens its own section and names the brand, also for the whole farm."""
    for size in ((1366, 768), (720, 450)):
        go(page, url, "videos", mode="simple", size=size)
        page.evaluate("FW.setBrand('')")
        page.locator("#nav a[data-view=canvas]").click()
        studio = page.locator("dialog.node-studio[open]")
        expect(studio.locator(".ns-title")).to_have_text("Персонажі")
        host = studio.locator("[data-part=characters]")
        expect(host.locator("[data-mascot=auto]")).to_be_in_viewport()
        first = studio.locator(".ns-settings .ns-col-body > *").first
        expect(first).to_have_attribute("data-part", "characters")
        expect(studio.locator("[data-kind=mascots]")).to_have_attribute("aria-pressed", "true")
        brand = studio.locator(".ns-brand .ui-select-btn")
        was = brand.inner_text()
        assert was in page.evaluate("FW.data.brands.map(b => b.name)"), was
        brand.click()
        page.locator(".ui-select-opt:not(.is-selected)").first.click()
        expect(brand).not_to_have_text(was)
        expect(studio.locator(".ns-title")).to_have_text("Персонажі")
        page.keyboard.press("Escape")
        expect(studio).to_have_count(0)
    go(page, url, "canvas")
    page.locator(".node[data-node=render]").dblclick(position={"x": 40, "y": 60})
    expect(page.locator("dialog.node-studio[open] .ns-title")).to_have_text("Монтаж")
    page.keyboard.press("Escape")


OFF = """() => { const out = [], root = [...document.querySelectorAll('dialog[open]')].at(-1) || document;
  for (const b of root.querySelectorAll('button, input, select, textarea')) {
    if (!b.disabled || !b.checkVisibility() || !b.getBoundingClientRect().width || b.getAttribute('aria-busy') === 'true') continue;
    if (!b.why || b.title !== b.why && !b.matches('.ui-select-btn')) out.push((b.getAttribute('aria-label') || b.textContent || b.name).trim().slice(0, 50));
  } return out; }"""


@check
def what_is_off_says_why(page: Page, url: str) -> None:
    """Pages, panels and studios hold no silent control, and a press on one that is off shows its reason."""
    silent = {}
    go(page, url, "canvas")
    for i in range(page.locator(NODES).count()):
        for way in ("FW.canvas.open(n.dataset.node)", "FW.openNodeStudio(n.info)"):
            page.evaluate(f"([q, i]) => {{ const n = document.querySelectorAll(q)[i]; {way}; }}", [NODES, i])
            page.wait_for_timeout(500)
            silent[way[:16], i] = page.evaluate(OFF)
            page.evaluate("FW.closeAll(); FW.closeInspector()")
    for route in ("videos", "videos/calendar", "videos/start", "analytics", "analytics/money", "analytics/health", "system/overview", "system/integrations",
                  "system/components", "system/storage", "system/build", "system/support", "system/logs"):
        go(page, url, route)
        page.wait_for_timeout(700)
        silent[route] = page.evaluate(OFF)
    go(page, url, "system/integrations")
    for name in SERVICES:
        service(page, name)
        silent[name] = page.evaluate(OFF)
        page.evaluate("FW.closeAll()")
    assert not any(silent.values()), {k: v for k, v in silent.items() if v}
    go(page, url, "system/build")
    page.get_by_role("button", name="Оновити програму").click(force=True)
    expect(page.locator(".toast").last).to_contain_text("Доступно у вікні Frankenstein.exe")
    page.evaluate("FW.openNodeStudio({type: 'script', brand: FW.data.brands[0].id})")
    card = page.locator(".ns-card.off").first
    card.scroll_into_view_if_needed()
    card.click(force=True)
    expect(page.locator(".toast").last).to_contain_text("не підключено")
    page.evaluate("FW.closeAll()")


def attempt(browser, fn, url: str) -> bool:
    page = browser.new_context(locale="uk-UA").new_page()
    page.set_default_timeout(8000)
    expect.set_options(timeout=8000)
    errors = []
    page.on("pageerror", lambda e: errors.append(str(e)))
    try:
        fn(page, url)
        assert not errors, errors
        print("ok  ", fn.__name__, flush=True)
        return True
    except (AssertionError, Error) as error:
        line = [f.lineno for f in traceback.extract_tb(error.__traceback__) if Path(f.filename).stem.startswith("workbench_ux")][-1]
        print("FAIL", fn.__name__, line, " ".join(str(error).split())[:700], flush=True)
        return False
    finally:
        page.context.close()


@contextmanager
def seeded():
    gate = Gate()
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        port = str(s.getsockname()[1])
    farm = threading.Thread(target=serve, args=(EXE, port), kwargs={"stop": gate})
    farm.start()
    try:
        while not gate.ready.wait(1):
            if not farm.is_alive():
                raise RuntimeError("the farm did not start")
        yield f"http://127.0.0.1:{port}/"
    finally:
        gate.done = True
        farm.join()


def main(names: list[str]) -> int:
    wanted = [fn for fn in CHECKS if not names or fn.__name__ in names]
    done = []
    if any(fn not in FREE for fn in wanted):
        with seeded() as url, sync_playwright() as p:
            browser = p.chromium.launch(channel="msedge", headless=True)
            done += [attempt(browser, fn, url) for fn in wanted if fn not in FREE]
    if FREE & set(wanted):
        with tempfile.TemporaryDirectory(dir=BASE / ".cache", ignore_cleanup_errors=True) as tmp:
            blank(Path(tmp))
            with farm(Path(tmp)) as (url, _), sync_playwright() as p:
                browser = p.chromium.launch(channel="msedge", headless=True)
                done += [attempt(browser, fn, url) for fn in wanted if fn in FREE]
    return 0 if done and all(done) else 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
