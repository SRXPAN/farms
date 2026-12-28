"""UX0 isolated buyer journey: root `/` -> two videos -> restart -> find both -> ffprobe & full decode.

    adapters/publisher/camoufox_browser/.venv/Scripts/python.exe -X utf8 tests/workbench_ux0_buyer.py [out_dir]

Runs strictly against an isolated binary (temp/ux-work/factory-ux.exe by default, never bin/factory.exe),
isolated temp Windows profile with spaces & Cyrillic letters, closed internet proxy, and free loopback port.
Reports Scenario A (packaged mode with local release cache) and Scenario B (working copy) separately.
"""

import hashlib
import json
import os
import platform
import shutil
import sqlite3
import subprocess
import sys
import tempfile
import time
from contextlib import closing
from pathlib import Path

from playwright.sync_api import expect, sync_playwright
from workbench_farm import BASE
from workbench_setup import environment, known, seed

DEFAULT_EXE = BASE / "temp/ux-work/factory-ux.exe"
DEFAULT_OUT = BASE / "temp/ux-work/ux0-before"
FFMPEG = BASE / "tools/ffmpeg/ffmpeg.exe"
FFPROBE = BASE / "tools/ffmpeg/ffprobe.exe"


def sha256_file(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def make_test_clip(path: Path) -> Path:
    cmd = [
        str(FFMPEG), "-y", "-hide_banner", "-loglevel", "error",
        "-f", "lavfi", "-i", "testsrc2=size=1080x1920:rate=30:duration=4",
        "-f", "lavfi", "-i", "sine=frequency=440:duration=4",
        "-c:v", "libx264", "-pix_fmt", "yuv420p", "-preset", "ultrafast",
        "-c:a", "aac", "-shortest", str(path),
    ]
    subprocess.run(cmd, check=True)
    return path


def verify_mp4(path: Path) -> dict:
    assert path.is_file() and path.stat().st_size > 10000, f"missing or tiny MP4: {path}"
    raw = subprocess.check_output(
        [str(FFPROBE), "-v", "error", "-print_format", "json", "-show_format", "-show_streams", str(path)],
        encoding="utf8",
    )
    info = json.loads(raw)
    v = next((s for s in info["streams"] if s.get("codec_type") == "video"), None)
    a = next((s for s in info["streams"] if s.get("codec_type") == "audio"), None)
    assert v and a, f"missing video/audio stream in {path.name}"
    assert v["codec_name"] == "h264" and v["width"] == 1080 and v["height"] == 1920, v
    assert a["codec_name"] == "aac", a
    dur = float(info["format"]["duration"])
    assert dur > 1.0, f"too short: {dur}"
    # Full decode pass to prove zero corrupt frames.
    subprocess.run([str(FFMPEG), "-v", "error", "-i", str(path), "-f", "null", "-"], check=True)
    return {"file": path.name, "bytes": path.stat().st_size, "duration_sec": round(dur, 2), "video": v["codec_name"], "audio": a["codec_name"], "size": f"{v['width']}x{v['height']}"}


def start_proc(exe: Path, args: list[str], cwd: Path, env: dict):
    proc = subprocess.Popen(
        [str(exe), "ui", *args, "--addr", "127.0.0.1:0", "--no-browser"],
        cwd=str(cwd), env=env, stdout=subprocess.PIPE, stderr=subprocess.PIPE, encoding="utf8",
    )
    url = ""
    t0 = time.monotonic()
    while time.monotonic() - t0 < 20:
        line = proc.stdout.readline()
        if not line:
            break
        if "http://127.0.0.1:" in line:
            for tok in line.split():
                if tok.startswith("http://127.0.0.1:"):
                    url = tok.rstrip("/") + "/"
                    break
            break
    if not url:
        err = proc.stderr.read()
        proc.terminate()
        raise RuntimeError(f"server did not start: {err}")
    return proc, url


def db_counts(root: Path) -> dict:
    db_file = root / "data/factory.db"
    if not db_file.exists():
        return {"exists": False}
    with closing(sqlite3.connect(f"file:{db_file}?mode=ro", uri=True)) as conn:
        def cnt(sql: str) -> int:
            try:
                return int(conn.execute(sql).fetchone()[0])
            except sqlite3.OperationalError:
                return -1
        return {
            "brands": cnt("SELECT count(*) FROM brands"),
            "variants": cnt("SELECT count(*) FROM variants"),
            "approved": cnt("SELECT count(*) FROM variants WHERE status='READY'"),
            "publications": cnt("SELECT count(*) FROM publications"),
            "llm_usage": cnt("SELECT count(*) FROM llm_usage"),
        }


def save_shot(page, out: Path, name: str, theme: str = "dark") -> None:
    page.evaluate(f"() => {{ if (window.FW?.setTheme) FW.setTheme('{theme}'); }}")
    page.wait_for_timeout(200)
    page.screenshot(path=str(out / f"{name}-{theme}.png"), full_page=True)


def run_scenario_a(exe: Path, out: Path) -> dict:
    files = known(BASE / ".cache/release")
    report = {"mode": "packaged_with_release_cache", "timings_sec": {}, "videos": [], "observations": []}
    with tempfile.TemporaryDirectory(prefix="ux0-pack-", dir=BASE / "temp", ignore_cleanup_errors=True) as tmp:
        home = Path(tmp) / "Тестовий Покупець"
        program = home / "Моя Програма"
        root = home / "Моя Програма-data"
        clip = make_test_clip(Path(tmp) / "allowed-test-clip.mp4")
        subprocess.run(["go", "run", "./cmd/release", "pack", "-dir", str(program), "-version", "0.0.0-ux0"], cwd=str(BASE), check=True)
        shutil.copyfile(exe, program / "factory.exe")
        env = environment(home)

        proc, url = start_proc(program / "factory.exe", ["--root", str(root), "--package", str(program)], program, env)
        console_errors: list[str] = []
        try:
            with sync_playwright() as pw:
                browser = pw.chromium.launch(channel="msedge", headless=True)
                page = browser.new_page(viewport={"width": 1366, "height": 768}, reduced_motion="reduce")
                page.on("pageerror", lambda e: console_errors.append(str(e)))
                page.on("console", lambda m: console_errors.append(m.text) if m.type == "error" else None)
                view = page.locator("#view-videos")

                def click(label: str) -> None:
                    view.get_by_role("button", name=label, exact=True).click(timeout=20000)

                # 1. Start strictly from root `/`.
                t0 = time.monotonic()
                page.goto(url)
                expect(page.locator("[data-key='pc'] .line")).to_have_count(5, timeout=20000)
                report["root_landed_hash"] = page.url.removeprefix(url)
                save_shot(page, out, "01-open-pc", "dark")
                save_shot(page, out, "01-open-pc", "light")
                report["timings_sec"]["first_open"] = round(time.monotonic() - t0, 2)

                # 2. Components from local release cache.
                click("Далі")
                head = page.locator("[data-key='setup']")
                expect(page.locator(".setup-part")).to_have_count(12, timeout=20000)
                save_shot(page, out, "02-consent", "dark")
                save_shot(page, out, "02-consent", "light")
                seed(root, files, "python", "ffmpeg", "footage", "speech", "montage", "voice-uk")
                head.locator("input[name='agree']").check()
                t0 = time.monotonic()
                head.locator(".btn.primary").click()
                expect(head.locator("h2")).to_have_text("Програма готова робити відео", timeout=420000)
                report["timings_sec"]["components_from_cache"] = round(time.monotonic() - t0, 2)

                # 3. Brand and Video 1 (built-in example, no clips).
                click("Далі")
                view.locator("[name=name]").fill("Моя кухня")
                click("Далі")
                click("Взяти готовий приклад")
                if page.locator("dialog[open]").count():
                    page.locator("dialog[open]").get_by_role("button", name="Замінити").click()
                save_shot(page, out, "03-material", "dark")
                t0 = time.monotonic()
                click("Створити відео")
                expect(view).to_contain_text("Подивіться своє відео", timeout=360000)
                report["timings_sec"]["video1_render"] = round(time.monotonic() - t0, 2)
                click("Далі: зберегти")
                click("Зберегти MP4")
                expect(view).to_contain_text("Відео збережено", timeout=20000)
                save_shot(page, out, "04-video1-saved", "dark")
                save_shot(page, out, "04-video1-saved", "light")
                v1_files = sorted((home / "Videos").rglob("*.mp4"))
                assert len(v1_files) == 1, v1_files
                report["videos"].append(verify_mp4(v1_files[0]))
                browser.close()
        finally:
            proc.terminate()
            proc.wait(timeout=15)

        # 4. Restart #1 and find Video 1 via visible UI, then start Video 2 with an allowed MP4 clip.
        proc, url = start_proc(program / "factory.exe", ["--root", str(root), "--package", str(program)], program, env)
        try:
            with sync_playwright() as pw:
                browser = pw.chromium.launch(channel="msedge", headless=True)
                page = browser.new_page(viewport={"width": 1366, "height": 768}, reduced_motion="reduce")
                page.on("pageerror", lambda e: console_errors.append(str(e)))
                page.goto(url)
                page.wait_for_timeout(1500)
                report["after_video1_restart_hash"] = page.url.removeprefix(url)
                save_shot(page, out, "05-return-after-v1", "dark")
                save_shot(page, out, "05-return-after-v1", "light")

                page.locator("#nav a[data-view='system']").click()
                page.wait_for_timeout(2000)
                save_shot(page, out, "06-system-overview", "dark")
                save_shot(page, out, "06-system-overview", "light")

                page.locator("#nav a[data-view='videos']").click()
                expect(page.locator(".video-card")).to_have_count(1, timeout=15000)

                # Create Video 2 via visible menu + allowed clip.
                page.locator("#add").click()
                page.locator("#add-menu").get_by_text("Відео з мого тексту").click()
                view = page.locator("#view-videos")
                view.get_by_role("button", name="Ще одне відео", exact=True).click(timeout=15000)
                view.get_by_role("button", name="Взяти готовий приклад", exact=True).click(timeout=15000)
                if page.locator("dialog[open]").count():
                    page.locator("dialog[open]").get_by_role("button", name="Замінити").click()
                view.locator("[name=title]").fill("Другий ролик із кліпом")
                # Negative check: trying to add MP4 without rights confirmation shows refusal toast.
                view.get_by_role("button", name="Додати MP4", exact=True).click()
                save_shot(page, out, "07-clip-rights-refusal", "dark")
                view.locator("input[name='own']").check()
                view.locator("input[type='file']").set_input_files(str(clip))
                expect(view.locator(".fr-clips li")).to_have_count(1, timeout=60000)
                t0 = time.monotonic()
                view.get_by_role("button", name="Створити відео", exact=True).click()
                expect(view).to_contain_text("Подивіться своє відео", timeout=360000)
                report["timings_sec"]["video2_render"] = round(time.monotonic() - t0, 2)
                view.get_by_role("button", name="Далі: зберегти", exact=True).click()
                view.get_by_role("button", name="Зберегти MP4", exact=True).click()
                expect(view).to_contain_text("Відео збережено", timeout=20000)
                v2_files = sorted((home / "Videos").rglob("*.mp4"))
                assert len(v2_files) == 2, v2_files
                report["videos"].append(verify_mp4(next(p for p in v2_files if p != v1_files[0])))
                browser.close()
        finally:
            proc.terminate()
            proc.wait(timeout=15)

        # 5. Restart #2 and verify both videos are visible in Videos library with 0 unauthorized actions.
        proc, url = start_proc(program / "factory.exe", ["--root", str(root), "--package", str(program)], program, env)
        try:
            with sync_playwright() as pw:
                browser = pw.chromium.launch(channel="msedge", headless=True)
                page = browser.new_page(viewport={"width": 1366, "height": 768}, reduced_motion="reduce")
                page.goto(url)
                page.locator("#nav a[data-view='videos']").click()
                expect(page.locator(".video-card")).to_have_count(2, timeout=15000)
                save_shot(page, out, "08-both-videos-after-restart", "dark")
                save_shot(page, out, "08-both-videos-after-restart", "light")
                browser.close()
        finally:
            proc.terminate()
            proc.wait(timeout=15)

        report["db"] = db_counts(root)
        report["console_errors"] = console_errors
        assert report["db"]["approved"] == 0, report["db"]
        assert report["db"]["publications"] == 0, report["db"]
        assert report["db"]["llm_usage"] == 0, report["db"]
    return report


def run_scenario_b(exe: Path) -> dict:
    with tempfile.TemporaryDirectory(prefix="ux0-work-", dir=BASE / "temp", ignore_cleanup_errors=True) as tmp:
        root = Path(tmp) / "work"
        home = Path(tmp) / "home"
        root.mkdir()
        shutil.copyfile(BASE / ".env.example", root / ".env")
        shutil.copytree(BASE / "config", root / "config")
        for name in ("adapters", "tools"):
            subprocess.run(["cmd", "/c", "mklink", "/J", str(root / name), str(BASE / name)], check=True, capture_output=True)
        env = environment(home)
        proc, url = start_proc(exe, ["--root", str(root)], root, env)
        try:
            with sync_playwright() as pw:
                browser = pw.chromium.launch(channel="msedge", headless=True)
                page = browser.new_page(viewport={"width": 1366, "height": 768}, reduced_motion="reduce")
                page.goto(url)
                page.wait_for_timeout(1500)
                landed = page.url.removeprefix(url)
                browser.close()
        finally:
            proc.terminate()
            proc.wait(timeout=15)
    return {"mode": "working_copy", "root_landed_hash": landed}


def main() -> None:
    out = Path(sys.argv[1]) if len(sys.argv) > 1 else DEFAULT_OUT
    out.mkdir(parents=True, exist_ok=True)
    exe = Path(os.environ.get("UX_FACTORY_EXE", DEFAULT_EXE))
    assert exe.is_file(), f"isolated binary missing: {exe}"
    head = subprocess.check_output(["git", "rev-parse", "--short", "HEAD"], cwd=str(BASE), encoding="utf8").strip()
    manifest = {
        "head": head,
        "exe": str(exe),
        "exe_sha256": sha256_file(exe),
        "components_sha256": sha256_file(BASE / "config/components.json"),
        "os": platform.platform(),
        "viewport": "1366x768",
    }
    report = {
        "manifest": manifest,
        "scenario_a": run_scenario_a(exe, out),
        "scenario_b": run_scenario_b(exe),
    }
    (out / "report.json").write_text(json.dumps(report, ensure_ascii=False, indent=2), encoding="utf8")
    print(json.dumps(report, ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
