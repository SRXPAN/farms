"""«Встановлення» in a clean browser profile: consent, a broken line, the rest of the download, damage and repair.

  workbench_setup.py <folder with downloaded files> [folder for screenshots]

The farm is a copy made by Setup in a folder with spaces and Cyrillic letters, with a system PATH and no network. The
files come from the cache of "go run ./cmd/release pin" (.cache/release): the test puts them where the program keeps its
unfinished downloads, one part at a time, as if the network came and went. Every byte is still checked by the program.
Run it with the interpreter of adapters/publisher/camoufox_browser.
"""

import hashlib
import json
import os
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

from playwright.sync_api import expect, sync_playwright
from workbench_farm import BASE, watch

DEAD = "http://127.0.0.1:9"  # nothing listens here: every request of the program fails like a pulled cable
LONG = 150000


def known(folder: Path) -> dict:
    return {hashlib.sha256(f.read_bytes()).hexdigest(): f for f in folder.iterdir() if f.is_file()}


def seed(root: Path, files: dict, *ids: str, part: float = 1) -> None:
    """Leaves the downloads of the named components on the disk, the last file only in part."""
    listed = {c["id"]: c for c in json.loads((root / "config/components.json").read_text(encoding="utf8"))["components"]}
    target = root / "tools/.components/downloads"
    target.mkdir(parents=True, exist_ok=True)
    for name in ids:
        for f in listed[name]["files"]:
            body = files[f["sha256"]].read_bytes()
            (target / (f["sha256"] + ".part")).write_bytes(body[: int(len(body) * part)])


def environment(home: Path) -> dict:
    windows = os.environ["SystemRoot"]
    (home / "temp").mkdir(parents=True)
    return {
        "SystemRoot": windows, "SystemDrive": os.environ["SystemDrive"], "ComSpec": f"{windows}\\System32\\cmd.exe", "PATH": f"{windows}\\System32;{windows}",
        "TEMP": str(home / "temp"), "TMP": str(home / "temp"), "USERPROFILE": str(home), "LOCALAPPDATA": str(home), "APPDATA": str(home),
        "HTTPS_PROXY": DEAD, "HTTP_PROXY": DEAD, "NO_PROXY": "127.0.0.1,localhost",
    }  # fmt: skip


def shot(page, out: Path | None, name: str) -> None:
    if out:
        page.screenshot(path=out / f"setup_{name}.png", full_page=True)


def scenario(page, url: str, root: Path, files: dict, out: Path | None) -> None:
    # A new copy opens the first video: the parts are its second step, nobody has to look for a tab.
    page.goto(url)
    expect(page).to_have_url(url + "#videos/start")
    expect(page.locator('[data-key="pc"] .line')).to_have_count(5)
    shot(page, out, "0_computer")
    page.locator("#view-videos").get_by_role("button", name="Далі").click()
    forward = page.locator("#view-videos footer .btn.primary")
    expect(forward).to_be_disabled()
    head = page.locator('[data-key="setup"]')
    expect(head.locator("h2")).to_have_text("Встановіть компоненти")
    parts = page.locator(".setup-part")
    expect(parts).to_have_count(12)
    for row in parts.all():
        expect(row.locator(".setup-terms a")).to_have_count(2)
        expect(row).to_contain_text("завантажити")
    shot(page, out, "1_choice")

    # Without a voice and without consent nothing starts.
    go = head.locator(".btn.primary")
    expect(go).to_be_disabled()
    uk = page.locator('[data-key="voice-uk"] input')
    expect(uk).to_be_checked()
    uk.uncheck()
    expect(head).to_contain_text("Виберіть хоча б один голос")
    uk.check()
    expect(head).not_to_contain_text("Виберіть хоча б один голос")
    head.locator('input[name="agree"]').check()
    expect(go).to_be_enabled()

    # The line breaks in the middle of the third component: the first two stay, the rest waits on the disk.
    seed(root, files, "python", "ffmpeg")
    seed(root, files, "footage", part=0.5)
    go.click()
    expect(head.locator("h2")).to_have_text("Встановлення не завершено", timeout=LONG)
    expect(page.locator('[data-key="ffmpeg"]')).to_have_attribute("data-condition", "ready")
    expect(page.locator('[data-key="footage"]')).to_have_attribute("data-condition", "absent")
    expect(page.locator('[data-key="footage"]')).to_contain_text("уже завантажено")
    expect(go).to_contain_text("Продовжити")
    shot(page, out, "2_broken_line")

    seed(root, files, "footage", "speech", "montage", "voice-uk")
    go.click()
    expect(head.locator("progress")).to_be_visible()
    shot(page, out, "3_progress")
    expect(head.locator("h2")).to_have_text("Програма готова робити відео", timeout=LONG)
    expect(page.locator('.setup-part[data-condition="ready"]')).to_have_count(6)
    expect(forward).to_be_enabled()
    shot(page, out, "4_ready")

    # The tab keeps the same cards for a later look, a repair and more voices.
    page.goto(url + "#system/setup")
    expect(page.locator('[data-key="pc"]')).to_contain_text("Рекомендований режим", timeout=LONG)

    # One changed byte is found and only that component is replaced.
    voice = next((root / "tools/models/piper").glob("uk_UA*.onnx"))
    body = bytearray(voice.read_bytes())
    body[len(body) // 2] ^= 1
    voice.write_bytes(body)
    env = root / "adapters/mutator/tts/.venv/component.json"
    before = env.stat().st_mtime_ns
    head.get_by_role("button", name="Звірити файли").click()
    expect(head.locator("h2")).to_have_text("Потрібен ремонт", timeout=LONG)
    row = page.locator('[data-key="voice-uk"]')
    expect(row).to_have_attribute("data-condition", "broken")
    shot(page, out, "5_damaged")
    seed(root, files, "voice-uk")
    row.get_by_role("button", name="Полагодити").click()
    page.locator("dialog").get_by_role("button", name="Замінити").click()
    expect(head.locator("h2")).to_have_text("Програма готова робити відео", timeout=LONG)
    assert env.stat().st_mtime_ns == before, "ремонт голосу торкнувся іншого компонента"

    # A closed window comes back to the next step. After «Пропустити» the program opens where the work is.
    page.goto("about:blank")
    page.goto(url)
    expect(page.locator("#view-videos .fr-steps [aria-current=step]")).to_contain_text("Бренд і мова")
    page.locator("#view-videos").get_by_role("button", name="Пропустити").click()
    page.locator("dialog[open]").get_by_role("button", name="Пропустити").click()
    expect(page.locator("#view-canvas")).to_be_visible()
    page.goto("about:blank")
    page.goto(url)
    expect(page.locator("#view-canvas")).to_be_visible()
    page.wait_for_timeout(500)
    assert "start" not in page.url and "setup" not in page.url
    checks = page.evaluate("fetch('/api/doctor').then(r => r.json())")["checks"]
    failed = {c["name"]: c["detail"] for c in checks if c["status"] == "FAIL"}
    # The settings of the model are the next step of the buyer, not a missing part.
    assert set(failed) <= {"config", "llm"}, failed


def main() -> None:
    files = known(Path(sys.argv[1]))
    out = Path(sys.argv[2]).resolve() if len(sys.argv) > 2 else None
    if out:
        out.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix="setup_", ignore_cleanup_errors=True) as tmp:
        home = Path(tmp).resolve() / "Користувач Іван"
        program, root = home / "Моя програма", home / "Моя програма-data"
        subprocess.run(["go", "run", "./cmd/release", "pack", "-dir", program, "-version", "0.0.0-test"], cwd=BASE, check=True)
        shutil.copyfile(BASE / "bin/factory.exe", program / "factory.exe")
        proc = subprocess.Popen(
            [program / "factory.exe", "ui", "--root", root, "--package", program, "--addr", "127.0.0.1:0", "--no-browser"],
            cwd=program, env=environment(home), stdout=subprocess.PIPE, encoding="utf8",
        )  # fmt: skip
        try:
            url = proc.stdout.readline().split()[2]
            with sync_playwright() as p:
                browser = p.chromium.launch(channel="msedge", headless=True)
                page = browser.new_context(viewport={"width": 1280, "height": 900}).new_page()
                errors = watch(page, url)
                try:
                    scenario(page, url, root, files, out)
                except Exception:
                    shot(page, out, "failed")
                    raise
                assert not errors, errors
                browser.close()
        finally:
            proc.terminate()
            proc.wait(timeout=10)
    print("Встановлення: згода, обрив, продовження, пошкодження й ремонт пройдено")


if __name__ == "__main__":
    main()
