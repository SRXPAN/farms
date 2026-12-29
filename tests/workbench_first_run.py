"""The first video of a new person in a clean profile: the real program, voice, montage and ffprobe.

    adapters/publisher/camoufox_browser/.venv/Scripts/python.exe -X utf8 tests/workbench_first_run.py [folder for pictures]

No key, model, channel or stock is connected and the internet is closed. The program is closed after every step and is
killed in the middle of the work. A second farm also fails on purpose and is repaired from «Підтримка». Both parts run side
by side. It is an automatic run: it says nothing about how a person copes without help.
"""

import json
import os
import sqlite3
import subprocess
import sys
import tempfile
import time
from contextlib import closing
from pathlib import Path

from playwright.sync_api import expect, sync_playwright
from workbench_connections import blank
from workbench_dom import assert_layout
from workbench_farm import BASE, HEADERS
from workbench_service import farm

FFMPEG = BASE / "tools/ffmpeg"


class Newcomer:
    def __init__(self, page, root: Path, home: Path, out: Path | None):
        self.page, self.root, self.home, self.out, self.url = page, root, home, out, ""
        self.view, self.count = page.locator("#view-videos"), 0

    def shot(self, name: str) -> None:
        assert_layout(self.page, name)
        if self.out:
            self.count += 1
            self.page.screenshot(path=self.out / f"{self.count:02d}-{name}.png", full_page=True)

    def state(self) -> dict:
        return self.page.request.get(self.url + "api/first-run", headers=HEADERS).json()

    def step(self, title: str) -> None:
        expect(self.view.locator(".fr-steps [aria-current=step]")).to_contain_text(title)

    def click(self, name: str) -> None:
        self.view.get_by_role("button", name=name, exact=True).click()

    def start(self):
        return farm(self.root, USERPROFILE=str(self.home))

    def reopen(self, url: str, title: str) -> None:
        self.url = url
        self.page.goto(url + "#videos/start")
        self.step(title)


def links(root: Path) -> list[Path]:
    """The programs of the farm without a copy of several gigabytes."""
    made = []
    for name in ("adapters", "tools"):
        subprocess.run(["cmd", "/c", "mklink", "/J", str(root / name), str(BASE / name)], check=True, capture_output=True)
        made.append(root / name)
    return made


def beginning(p: Newcomer) -> None:
    with p.start() as (url, _):
        p.url = url
        p.page.goto(url)
        p.page.locator("#add").click()
        p.page.locator("#add-menu").get_by_text("Відео з мого тексту").click()
        p.step("Комп’ютер")
        expect(p.view).to_contain_text("Ключі, канали й платні сервіси не потрібні")
        p.view.locator(".details summary", has_text="Технічні деталі").click()
        expect(p.view.locator(".setup-page .line").first).to_be_visible()
        p.shot("computer")
        p.click("Далі")
        p.step("Бренд і мова")
        p.click("Далі")
        expect(p.view.locator("[name=name]")).to_be_focused()
        p.shot("brand")
    with p.start() as (url, _):
        p.reopen(url, "Бренд і мова")
        p.view.locator("[name=name]").fill("Моя кухня")
        p.click("Далі")
        p.step("Матеріал")
        expect(p.view.locator("footer .btn.primary")).to_be_disabled()
        p.view.locator("[name=text]").fill("Замало слів.")
        expect(p.view.locator("footer")).to_contain_text("Напишіть назву")
        p.view.locator("[name=title]").fill("Мій ранок")
        expect(p.view.locator("footer")).to_contain_text("Додайте тексту")
        p.shot("short-text")
        for _ in range(30):  # nobody presses «save»: the words are kept while they are typed
            if p.state()["text"] == "Замало слів." and p.state()["title"] == "Мій ранок":
                break
            p.page.wait_for_timeout(100)


def material(p: Newcomer, clip: Path) -> None:
    with p.start() as (url, _):
        p.reopen(url, "Матеріал")
        expect(p.view.locator("[name=title]")).to_have_value("Мій ранок")
        expect(p.view.locator("[name=text]")).to_have_value("Замало слів.")
        p.click("Взяти готовий приклад")
        p.page.evaluate("async () => { document.querySelector('#view-videos [name=text]').dataset.old = '1'; await FW.refresh(); }")
        expect(p.view.locator("[name=text][data-old]")).to_have_count(0)  # the step was drawn anew under the open question
        p.page.locator("dialog[open]").get_by_role("button", name="Замінити").click()
        expect(p.view.locator("footer .btn.primary")).to_be_enabled()
        # Rights come first, then a wrong file is refused in plain words.
        p.click("Додати MP4")
        expect(p.page.locator(".toast").last).to_contain_text("права")
        p.view.get_by_text("Це мої кліпи").click()
        broken = clip.with_name("broken.mp4")
        broken.write_bytes(b"not a film")
        p.view.locator("input[type=file]").set_input_files(broken)
        expect(p.page.locator(".toast").last).to_contain_text("не схожий")
        p.view.get_by_text("Це мої кліпи").click()
        p.view.locator("input[type=file]").set_input_files(clip)
        expect(p.view.locator(".fr-clips li")).to_have_count(1, timeout=60_000)
        p.shot("material")
        p.page.set_viewport_size({"width": 760, "height": 900})
        p.page.locator("#theme").click()
        p.shot("material-narrow-light")
        p.page.locator("#theme").click()
        p.page.set_viewport_size({"width": 1360, "height": 860})
        p.click("Створити відео")
        p.step("Перегляд")
        expect(p.view).to_contain_text("Озвучуємо текст")
        p.shot("working")
        p.click("Зупинити")
        expect(p.view).to_contain_text("Роботу зупинено", timeout=30_000)
        p.shot("stopped")
        first = p.state()["variant"]
        p.click("Продовжити")
        expect(p.view).to_contain_text("Подивіться своє відео", timeout=240_000)
        assert p.state()["variant"] == first, "a second video was made"
        expect(p.view.locator(".fr-steps li").nth(5).get_by_role("button")).to_be_visible()  # saving is open now
        p.view.get_by_role("button", name="Дивитися відео").click()
        video = p.view.locator("video")
        expect(video).to_be_visible()
        for _ in range(50):
            seen = video.evaluate("v => [v.currentTime, v.duration, v.videoWidth, v.videoHeight, v.error?.code || 0]")
            if seen[0] > 0.3:
                break
            p.page.wait_for_timeout(100)
        assert seen[0] > 0.3 and seen[1] > 20 and seen[2:] == [1080, 1920, 0], seen
        p.shot("watch")


def support(p: Newcomer) -> None:
    """A stopped work is explained, repeated from the common list and its report holds nothing of the person."""
    voices = {f: f.stat().st_mtime_ns for f in p.root.glob("temp/**/voice/*") if f.is_file()}
    with closing(sqlite3.connect(p.root / "data/factory.db", isolation_level=None)) as db:  # the program is closed: a check of the file has failed
        made = db.execute("SELECT id FROM variants").fetchone()[0]
        db.execute("UPDATE variants SET status='FAILED',error_code='TIMEOUT',error_reason='TIMEOUT: watchdog, C:\\Users\\Secret\\film.mp4' WHERE id=?", (made,))
    page = p.page
    with p.start() as (url, _):
        p.reopen(url, "Перегляд")
        expect(p.view).to_contain_text("Відео не вийшло")
        p.shot("failed")
        page.goto(url + "#system/support")
        view = page.locator("#view-system")
        row = view.locator(".line", has_text="Збій")
        expect(row).to_contain_text("Час вичерпано")
        expect(view).to_contain_text("Викликів моделі ще не було")
        info = page.request.get(url + "api/info", headers=HEADERS).json()
        assert info["model_off"] and not info["config_errors"], "a model nobody asked for is shown as a fault"
        p.shot("support")
        view.get_by_role("button", name="Показати вміст").click()
        report = view.locator(".sup-text")
        expect(report).to_be_visible(timeout=90_000)
        text = report.inner_text()
        for private in ("Моя кухня", "спокійного ранку", "Secret", "My kitchen", str(p.root), str(p.home)):
            assert private not in text, private
        assert made in text and "TIMEOUT" in text, text
        folder = p.home / "Documents" / "Frankenstein"
        assert not folder.exists(), "a look has written a file"
        p.shot("report")
        page.set_viewport_size({"width": 760, "height": 900})
        page.locator("#theme").click()
        p.shot("narrow-light")
        page.locator("#theme").click()
        page.set_viewport_size({"width": 1360, "height": 860})
        view.get_by_role("button", name="Зберегти файл").click()
        expect(view).to_contain_text(str(folder))
        saved = list(folder.iterdir())
        assert len(saved) == 1 and saved[0].read_text(encoding="utf8").strip() == text.strip(), saved
        row.get_by_role("button", name="Повторити").click()
        expect(row).to_have_count(0, timeout=60_000)  # done and gone from the list without a click
        p.reopen(url, "Перегляд")
        expect(p.view).to_contain_text("Подивіться своє відео", timeout=120_000)
        same = {f: f.stat().st_mtime_ns for f in voices if f.exists()}
        assert same == voices, "the ready voice was read again"
        assert p.state()["variant"] == made


def saving(p: Newcomer) -> Path:
    with p.start() as (url, _):
        p.reopen(url, "Перегляд")
        p.click("Далі: зберегти")
        p.step("Збереження")
        expect(p.view).to_contain_text(str(p.home / "Videos" / "Frankenstein"))
        p.shot("save")
        p.click("Зберегти MP4")
        expect(p.view).to_contain_text("Відео збережено")
        p.shot("saved")
        state = p.state()
        counts = {name: p.page.request.get(url + "api/" + name, headers=HEADERS).json() for name in ("brands", "variants")}
        assert [len(v) for v in counts.values()] == [1, 1] and counts["variants"][0]["status"] == "REVIEW_BUFFER", "a twin or an approval nobody gave"
        p.click("Ще одне відео")
        p.step("Матеріал")
        expect(p.view.locator("[name=text]")).to_have_value("")
        p.click("Закрити")
        expect(p.page.locator("#view-videos .cr-head")).to_have_count(0)
        spent = p.page.request.get(url + "api/llm/spending", headers=HEADERS)
        assert spent.ok, spent.text()
    return Path(state["saved"])


def probe(film: Path) -> None:
    raw = subprocess.run([FFMPEG / "ffprobe.exe", "-v", "error", "-show_streams", "-show_format", "-of", "json", film], capture_output=True, check=True).stdout
    info = json.loads(raw)
    kinds = {s["codec_type"]: s for s in info["streams"]}
    assert (kinds["video"]["width"], kinds["video"]["height"], kinds["video"]["codec_name"]) == (1080, 1920, "h264"), kinds["video"]
    seconds = float(info["format"]["duration"])
    assert kinds["audio"]["codec_name"] == "aac" and 20 < seconds < 120, info["format"]
    # Every frame decodes and the sound is not silence.
    out = subprocess.run([FFMPEG / "ffmpeg.exe", "-v", "info", "-i", film, "-af", "volumedetect", "-f", "null", "-"], capture_output=True, text=True, encoding="utf8", check=True).stderr
    loud = float(out.split("mean_volume:")[1].split()[0])
    assert loud > -40, loud
    print(f"MP4: {film.name}, {seconds:.1f} s, 1080x1920 h264+aac, mean {loud} dB")


def killed(p: Newcomer) -> None:
    """The order is sent like the page sends it, then the program is killed in the middle of the work."""
    with p.start() as (url, _):
        p.url, api = url, p.page.request
        call = lambda path, method, body=None: api.fetch(url + "api/first-run" + path, method=method, headers=HEADERS, data=body)
        assert call("", "PUT", {"pc_seen": True}).ok
        voice = next(v for v in call("/brand", "POST", {"name": "Моя кухня", "language": "uk-UA"}).json()["voices"] if v["language"] == "uk-UA")
        assert call("", "PUT", {"title": voice["sample_title"], "text": voice["sample_text"]}).ok
        made = call("/make", "POST", {})
        assert made.ok, made.text()
        first, limit = p.state()["variant"], time.time() + 120
        while not list((p.root / "temp").rglob("voice/*.wav")) and not list((p.root / "temp").rglob("words.json")):
            assert time.time() < limit, "no voice"
            time.sleep(0.2)
    # The window of the program was closed by force in the middle of the work.
    with p.start() as (url, _):
        p.reopen(url, "Перегляд")
        expect(p.view).to_contain_text("Роботу зупинено")
        p.click("Продовжити")
        expect(p.view).to_contain_text("Подивіться своє відео", timeout=240_000)
        assert p.state()["variant"] == first, "a second video was made"


def path_part(p: Newcomer, clip: Path) -> None:
    subprocess.run([FFMPEG / "ffmpeg.exe", "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=720x1280:r=30:d=9", "-c:v", "libx264", "-pix_fmt", "yuv420p", clip], check=True)
    beginning(p)
    material(p, clip)
    probe(saving(p))


def support_part(p: Newcomer, _clip: Path) -> None:
    killed(p)
    support(p)


PARTS = {"path": path_part, "support": support_part}


def run_part(name: str, out: Path | None) -> None:
    began = time.time()
    with tempfile.TemporaryDirectory(prefix="first-run-", ignore_cleanup_errors=True) as tmp, sync_playwright() as pw:
        root, home, errors = Path(tmp) / "farm", Path(tmp) / "home", []
        root.mkdir()
        home.mkdir()
        blank(root)
        made = links(root)
        browser = pw.chromium.launch(channel="msedge", headless=True)
        try:
            page = browser.new_context(viewport={"width": 1360, "height": 860}, reduced_motion="reduce").new_page()
            page.on("pageerror", lambda e: errors.append(str(e)))
            PARTS[name](Newcomer(page, root, home, out), Path(tmp) / "My kitchen.mp4")
            assert not errors, errors
        finally:
            browser.close()
            for link in made:
                os.rmdir(link)  # only the link: the programs themselves stay
    print(f"first run, {name}: OK in {time.time() - began:.0f} s (automatic run, not a participant)", flush=True)


def main() -> None:
    args = sys.argv[1:]
    part = args.pop(0) if args and args[0] in PARTS else ""
    out = Path(args[0]) if args else None
    if part:
        if out:
            (out := out / part).mkdir(parents=True, exist_ok=True)
        return run_part(part, out)
    jobs = [subprocess.Popen([sys.executable, "-X", "utf8", __file__, name, *args]) for name in PARTS]
    codes = [job.wait() for job in jobs]
    if any(codes):
        raise SystemExit(1)


if __name__ == "__main__":
    main()
