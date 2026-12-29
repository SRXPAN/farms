"""«Створити нову редакцію»: a phrase changed in the review really reaches the script, the voice and the picture.

    adapters/publisher/camoufox_browser/.venv/Scripts/python.exe -X utf8 tests/workbench_ux_rebuild.py

A real local voice and montage in a clean profile, two videos of one brand and one of another, about three minutes. The
internet is closed. The kept version and the neighbours are compared byte by byte. FACTORY_TEST_EXE picks another build.
"""

import hashlib
import json
import os
import re
import sqlite3
import subprocess
import tempfile
import time
from contextlib import closing, contextmanager
from pathlib import Path

from playwright.sync_api import expect, sync_playwright
from workbench_connections import blank
from workbench_farm import BASE, EXE, HEADERS, environment
from workbench_first_run import links


class Farm:
    def __init__(self, page, root: Path, url: str):
        self.page, self.root, self.url = page, root, url

    def call(self, path: str, method: str = "GET", body=None):
        reply = self.page.request.fetch(self.url + "api/" + path, method=method, headers=HEADERS, data=body, timeout=60_000)
        assert reply.ok, (path, reply.text())
        return reply.json()

    def row(self, video: str) -> dict:
        with closing(sqlite3.connect(self.root / "data/factory.db", timeout=10)) as db:
            db.row_factory = sqlite3.Row
            return dict(db.execute("SELECT * FROM variants WHERE id=?", (video,)).fetchone())

    def said(self, video: str) -> str:
        return " ".join(s["narration"] for s in json.loads(self.row(video)["script_json"])["scenes"])

    def state(self, video: str) -> tuple:
        row = self.row(video)
        return row["script_json"], row["status"], row["updated_at"], hashlib.sha256(Path(row["video_path"]).read_bytes()).hexdigest()

    def wait(self, limit: int = 240) -> None:
        until = time.time() + limit
        time.sleep(1)
        while self.call("run")["running"]:
            assert time.time() < until, "the work does not end"
            time.sleep(0.5)

    def make(self, brand: str, title: str) -> str:
        """The first video as its wizard orders it."""
        self.call("first-run", "PUT", {"restart": True})
        self.call("first-run", "PUT", {"pc_seen": True})
        view = self.call("first-run/brand", "POST", {"name": brand, "language": "uk-UA"})
        voice = next(v for v in view["voices"] if v["language"] == "uk-UA")
        self.call("first-run", "PUT", {"title": title, "text": voice["sample_text"]})
        self.call("first-run/make", "POST", {})
        self.wait()
        video = self.call("first-run")["variant"]
        assert self.row(video)["status"] == "REVIEW_BUFFER", self.row(video)
        return video


@contextmanager
def farm(root: Path, home: Path):
    """The clean profile of workbench_service.farm, with the build under test."""
    env = {k: v for k, v in environment().items() if not k.startswith(("LLM_", "TELEGRAM_", "TTS_", "PROXY_", "HARDWARE_", "DISK_"))}
    env |= {"HTTPS_PROXY": "http://127.0.0.1:9", "HTTP_PROXY": "http://127.0.0.1:9", "NO_PROXY": "127.0.0.1,localhost", "USERPROFILE": str(home)}
    with (root / "program.log").open("w+", encoding="utf8") as log:
        proc = subprocess.Popen([EXE, "ui", "--addr", "127.0.0.1:0", "--no-browser"], cwd=root, env=env, stdout=log, stderr=subprocess.STDOUT)
        try:
            for _ in range(100):
                if url := re.search(r"http://127\.0\.0\.1:\d+/", (root / "program.log").read_text(encoding="utf8")):
                    break
                assert proc.poll() is None, "the program did not start"
                time.sleep(0.2)
            yield url.group()
        finally:
            proc.terminate()
            proc.wait(timeout=10)


def typed_text(f: Farm) -> None:
    """The core refuses to keep the text of the first video: the page says so and the words survive a closed page."""
    f.call("first-run", "PUT", {"pc_seen": True})
    f.call("first-run/brand", "POST", {"name": "Інша", "language": "uk-UA"})
    page, text, line = f.page, f.page.locator("#view-videos [name=text]"), f.page.locator("#view-videos .fr-kept")
    page.goto(f.url + "#videos/start")
    text.wait_for()
    page.route("**/api/first-run", lambda r: r.fulfill(status=500, json={"error": "диск не відповів"}) if r.request.method == "PUT" else r.continue_())
    text.fill("Мої слова про ранок")
    expect(line).to_contain_text("Не збережено")
    assert f.call("first-run")["text"] == ""
    page.goto("about:blank")
    page.goto(f.url + "#videos/start")
    expect(text).to_have_value("Мої слова про ранок")
    page.unroute("**/api/first-run")
    line.get_by_role("button", name="Повторити").click()
    expect(line).to_have_text("Збережено")
    assert f.call("first-run")["text"] == "Мої слова про ранок"
    # Another window started from the same words: it does not wipe the later ones without a choice.
    second = page.context.new_page()
    second.goto(f.url + "#videos/start")
    late, told = second.locator("#view-videos [name=text]"), second.locator("#view-videos .fr-kept")
    expect(late).to_have_value("Мої слова про ранок")
    text.fill("Перше вікно дописало своє")
    expect(line).to_have_text("Збережено")
    late.fill("Друге вікно")
    expect(told).to_contain_text("Не збережено")
    assert f.call("first-run")["text"] == "Перше вікно дописало своє"
    expect(late).to_have_value("Друге вікно")
    told.get_by_role("button", name="Залишити мій").click()
    expect(told).to_have_text("Збережено")
    assert f.call("first-run")["text"] == "Друге вікно"
    second.close()
    page.goto("about:blank")


def the_line_under_the_text_tells_the_truth(f: Farm) -> None:
    """A page that was drawn while the person had begun to type is thrown away. The line of the visible one still speaks."""
    page = f.page
    page.goto("about:blank")
    page.goto(f.url + "#videos/start")
    text, line = page.locator("#view-videos [name=text]"), page.locator("#view-videos .fr-kept[role=status]")
    text.wait_for()
    held = []
    page.route("**/api/first-run", lambda route: held.append(route) if route.request.method == "GET" else route.continue_())
    page.evaluate("void FW.backgroundRefresh()")
    for _ in range(100):
        if held:
            break
        page.wait_for_timeout(50)
    text.focus()
    for route in held:
        route.continue_()
    page.unroute("**/api/first-run")
    page.wait_for_timeout(700)  # the second page is ready and is not shown
    text.fill("Слова, які пише людина")
    expect(line).to_have_text("Збережено")
    page.route("**/api/first-run", lambda route: route.fulfill(status=500, json={"error": "диск не відповів"}) if route.request.method == "PUT" else route.continue_())
    text.fill("Слова, які не записалися")
    expect(line).to_contain_text("Не збережено")
    page.unroute("**/api/first-run")
    line.get_by_role("button", name="Повторити").click()
    expect(line).to_have_text("Збережено")
    page.goto("about:blank")


def words_of_another_video(f: Farm) -> None:
    """Unwritten words of a made video do not slip into the next one, and they are not thrown away either."""
    page, text = f.page, f.page.locator("#view-videos [name=text]")
    page.goto(f.url + "#videos/start")
    page.locator("#view-videos").get_by_role("button", name="Змінити текст").click()
    page.route("**/api/first-run", lambda r: r.fulfill(status=500, json={"error": "диск не відповів"}) if r.request.method == "PUT" else r.continue_())
    text.fill("Незбережене для старого відео")
    expect(page.locator("#view-videos .fr-kept").last).to_contain_text("Не збережено")
    page.unroute("**/api/first-run")
    before = f.call("first-run")
    f.call("first-run", "PUT", {"restart": True})
    page.goto("about:blank")
    page.goto(f.url + "#videos/start")
    expect(text).to_have_value("")
    page.get_by_role("button", name="Вставити", exact=True).click()
    expect(text).to_have_value("Незбережене для старого відео")
    expect(page.locator("#view-videos .fr-kept")).to_have_text("Збережено")
    page.goto("about:blank")
    assert before["variant"] and not f.call("first-run")["variant"]


def scenario(f: Farm) -> None:
    page = f.page
    typed_text(f)
    the_line_under_the_text_tells_the_truth(f)
    other, neighbour, video = f.make("Інша", "Чужий ранок"), f.make("Моя кухня", "Сусідній ранок"), f.make("Моя кухня", "Мій ранок")
    kept = [f.state(v) for v in (other, neighbour)]
    before, words = f.state(video), f.said(video)

    page.goto(f.url + "#videos")
    page.locator("#view-videos:not([aria-busy]):visible").wait_for()
    page.evaluate("id => FW.studio(id)", video)
    page.get_by_role("button", name="Текст і хвиля").click()
    review = page.get_by_role("dialog", name="Перегляд відео", exact=True)
    expect(review.locator(".vr-wave")).to_have_attribute("data-wave", "ready", timeout=30_000)
    cue = review.locator(".vr-cue").nth(2)
    old = cue.locator(".vr-jump > span").inner_text()
    new = old.rsplit(" ", 1)[0] + " кавуном"
    cue.locator(".vr-cue-act").first.click()
    page.get_by_role("dialog", name="Виправити субтитри").locator("textarea").fill(new)
    page.get_by_role("button", name="Застосувати").click()
    expect(review.locator(".vr-saved")).to_have_text("Збережено")
    assert f.state(video) == before, "a phrase of the SRT has touched the video"

    # The copy cannot be kept: nothing is rebuilt and the edit stays.
    page.route("**/revisions/snapshot", lambda r: r.fulfill(status=409, json={"error": "не вдалося зберегти копію версії"}))
    review.get_by_role("button", name="Змінити ролик").click()
    d = page.get_by_role("dialog", name="Змінити ролик", exact=True)
    expect(d).to_contain_text("кавуном")
    d.get_by_role("button", name="Створити нову редакцію").click()
    expect(d).to_contain_text("Нову редакцію не створено")
    assert f.state(video) == before, "the video is changed without a kept copy"
    page.unroute("**/revisions/snapshot")
    page.screenshot(path=BASE / "temp/orc-ux/rebuild.png") if (BASE / "temp/orc-ux").is_dir() else None
    d.get_by_role("button", name="Створити нову редакцію").dblclick()
    expect(page.locator("dialog[open]")).to_have_count(0, timeout=30_000)
    f.wait()

    after = f.state(video)
    assert "кавуном" in f.said(video) and len(f.said(video).split()) == len(words.split()), (words, f.said(video))
    assert after[1] == "REVIEW_BUFFER" and after[3] != before[3], "the picture is the old one"
    assert "кавуном" in (Path(f.row(video)["video_path"]).parent / "subs.ass").read_text(encoding="utf8").replace("{", " {"), "the subtitles tell the old words"
    versions = f.call(f"variants/{video}/revisions")["revisions"]
    assert len(versions) == 1 and versions[0]["has_video"] and versions[0]["whole"], versions
    copies = [hashlib.sha256(p.read_bytes()).hexdigest() for p in (f.root / "data/revisions" / video).rglob("*.mp4")]
    assert before[3] in copies, "the previous video is not in the history"
    assert "кавуном" in f.call("first-run")["text"], "the step «Текст» still tells the old words"
    assert [f.state(v) for v in (other, neighbour)] == kept, "a neighbour is changed"
    assert len(f.call("variants")) == 3, "a twin was made"
    # The editor of the same video: scenes of the drawn host have no footage and that is not an error. A refusal keeps the text.
    order = []
    page.on("request", lambda r: order.append(r.url.rsplit("/", 1)[-1]) if r.method in ("PUT", "POST") else None)
    page.route("**/storyboard", lambda r: r.fulfill(status=409, json={"error": "дані змінилися"}) if r.request.method == "PUT" else r.continue_())
    page.evaluate("id => FW.openStory(FW.data.variants.find(v => v.id === id))", video)
    story = page.get_by_role("dialog", name="Текст і кадри", exact=True)
    scene = story.locator("[name=narration_0]")
    scene.fill(scene.input_value() + " Дописано.")
    story.get_by_role("button", name="Зробити відео").click()
    expect(page.locator(".toast.bad").last).to_be_visible()
    assert order[:2] == ["snapshot", "storyboard"], order
    expect(scene).to_have_value(re.compile("Дописано"))
    page.keyboard.press("Escape")
    expect(page.get_by_role("dialog", name="Закрити без збереження?")).to_be_visible()
    page.goto("about:blank")
    words_of_another_video(f)
    print("rebuild: OK,", versions[0]["summary"])


def main() -> None:
    with tempfile.TemporaryDirectory(prefix="ux-rebuild-") as tmp, sync_playwright() as pw:
        root, home = Path(tmp) / "farm", Path(tmp) / "home"
        root.mkdir()
        home.mkdir()
        blank(root)
        made = links(root)
        edge = pw.chromium.launch(channel="msedge", headless=True)
        try:
            with farm(root, home) as url:
                page = edge.new_context(viewport={"width": 1440, "height": 900}).new_page()
                page.goto(url)
                scenario(Farm(page, root, url))
        finally:
            edge.close()
            for link in made:
                os.rmdir(link)  # only the link: the programs themselves stay


if __name__ == "__main__":
    main()
