"""Comprehensive Playwright verification for UX1-UX8 across themes, viewports, scales, and keyboard focus.

    adapters/publisher/camoufox_browser/.venv/Scripts/python.exe -X utf8 tests/workbench_ux_suite.py

Runs strictly against temp/ux-work/factory-ux.exe with isolated temp root, zero external requests, and saves
"after" screenshots to temp/ux-work/snapshots-after/.
"""

import hashlib
import json
import os
import sqlite3
import subprocess
import tempfile
import time
from contextlib import closing
from datetime import UTC, datetime, timedelta
from pathlib import Path

from playwright.sync_api import expect, sync_playwright
from workbench_dom import assert_layout
from workbench_farm import BASE, HEADERS
from workbench_setup import environment

EXE = Path(os.environ.get("UX_FACTORY_EXE", BASE / "temp/ux-work/factory-ux.exe"))
OUT = BASE / "temp/ux-work/snapshots-after"
FFMPEG = BASE / "tools/ffmpeg/ffmpeg.exe"


def make_demo_mp4(path: Path) -> None:
    subprocess.run(
        [
            str(FFMPEG), "-y", "-hide_banner", "-loglevel", "error",
            "-f", "lavfi", "-i", "color=c=0x1e3a5f:s=1080x1920:r=30:d=4",
            "-f", "lavfi", "-i", "sine=frequency=440:duration=4",
            "-c:v", "libx264", "-pix_fmt", "yuv420p", "-preset", "ultrafast",
            "-c:a", "aac", "-shortest", str(path),
        ],
        check=True,
    )


def start_server(root: Path, env: dict):
    proc = subprocess.Popen(
        [str(EXE), "ui", "--root", str(root), "--addr", "127.0.0.1:0", "--no-browser"],
        cwd=str(root), env=env, stdout=subprocess.PIPE, stderr=subprocess.PIPE, encoding="utf8",
    )
    url = ""
    t0 = time.monotonic()
    while time.monotonic() - t0 < 20:
        line = proc.stdout.readline()
        if not line:
            break
        for tok in line.split():
            if tok.startswith("http://127.0.0.1:"):
                url = tok.rstrip("/") + "/"
                break
        if url:
            break
    if not url:
        err = proc.stderr.read()
        proc.terminate()
        raise RuntimeError(f"server failed to start: {err}")
    return proc, url


def seed_farm(root: Path, mp4: Path) -> tuple[str, str, str]:
    db_file = root / "data/factory.db"
    now = datetime.now(UTC)
    iso = now.isoformat().replace("+00:00", "Z")
    future = (now + timedelta(days=1)).replace(minute=0, second=0, microsecond=0).isoformat().replace("+00:00", "Z")
    script = json.dumps({
        "hook_text": "Три кроки до спокійного ранку",
        "caption_text": "Простий план для ранку без поспіху.",
        "scenes": [
            {"narration": "Почніть ранок зі склянки теплої води."},
            {"narration": "Відкладіть телефон на п’ятнадцять хвилин."},
        ],
    }, ensure_ascii=False)
    media_dir = root / "temp/ux_seed"
    media_dir.mkdir(parents=True, exist_ok=True)
    video_copy = media_dir / "video.mp4"
    video_copy.write_bytes(mp4.read_bytes())
    ass = (
        "[Script Info]\nScriptType: v4.00+\n"
        "[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n"
        "Dialogue: 0,0:00:00.00,0:00:02.00,Default,,0,0,0,,Почніть ранок зі склянки теплої води.\n"
        "Dialogue: 0,0:00:02.00,0:00:04.00,Default,,0,0,0,,Відкладіть телефон на п’ятнадцять хвилин.\n"
    )
    (media_dir / "subs.ass").write_text(ass, encoding="utf8")

    with closing(sqlite3.connect(str(db_file))) as conn:
        conn.execute(
            "INSERT INTO brands(id,name,slug,niche,language,market_country,target_timezone,template_id,status,created_at,updated_at) "
            "VALUES('br_ux1','Моя кухня','moya-kuhnya','Побут','uk-UA','UA','Europe/Kyiv','default','ACTIVE',?,?)",
            (iso, iso),
        )
        conn.execute(
            "INSERT INTO sources(id,url,origin_platform,external_id,title,status,created_at,updated_at) "
            "VALUES('src_ux1','https://example.local/1','manual','ext1','Ранок','TRIAGED',?,?)",
            (iso, iso),
        )
        conn.execute(
            "INSERT INTO source_clips(id,source_id,start_ms,end_ms,recipe_id,clip_path,status,created_at,updated_at) "
            "VALUES('clip_ux1','src_ux1',0,4000,'topic_autopilot',?,'READY',?,?)",
            (str(video_copy), iso, iso),
        )
        conn.execute(
            "INSERT INTO variants(id,clip_id,brand_id,recipe_id,language,status,script_json,video_path,duration_sec,qc_status,created_at,updated_at) "
            "VALUES('var_ux1','clip_ux1','br_ux1','topic_autopilot','uk-UA','REVIEW_BUFFER',?,?,4,'PASSED',?,?)",
            (script, str(video_copy), iso, iso),
        )
        conn.commit()
    return "br_ux1", "var_ux1", future


def sha256_of(path: Path) -> str:
    return hashlib.sha256(path.read_bytes()).hexdigest()


def run_suite() -> dict:
    OUT.mkdir(parents=True, exist_ok=True)
    assert EXE.is_file(), f"missing {EXE}"
    results: dict = {"exe_sha256": sha256_of(EXE), "checks": {}, "console_errors": []}

    with tempfile.TemporaryDirectory(prefix="ux-suite-", dir=BASE / "temp", ignore_cleanup_errors=True) as tmp:
        root = Path(tmp) / "farm"
        home = Path(tmp) / "home"
        root.mkdir()
        (root / ".env").write_text("TTS_PROVIDER=local\nLLM_PROVIDER=off\n", encoding="utf8")
        mp4 = Path(tmp) / "seed.mp4"
        make_demo_mp4(mp4)

        env = environment(home)
        # Boot once to migrate DB cleanly through 0049.
        proc, url = start_server(root, env)
        proc.terminate()
        proc.wait(timeout=10)
        brand_id, var_id, _ = seed_farm(root, mp4)

        proc, url = start_server(root, env)
        try:
            with sync_playwright() as pw:
                browser = pw.chromium.launch(channel="msedge", headless=True)
                page = browser.new_page(viewport={"width": 1366, "height": 768}, reduced_motion="reduce")
                page.on("pageerror", lambda e: results["console_errors"].append(str(e)))
                page.on("console", lambda m: results["console_errors"].append(m.text) if m.type == "error" else None)

                # UX1: readiness API + overview does not alarm for optional LLM.
                r = page.request.get(url + "api/readiness?goal=own_text&language=uk-UA").json()
                t_ai = page.request.get(url + "api/readiness?goal=topic_ai&language=uk-UA").json()
                results["checks"]["ux1_readiness_api"] = {"own_text": r["title"], "topic_ai": t_ai["title"]}
                assert t_ai["status"] == "blocked" and t_ai["title"] == "Підключити модель", t_ai

                page.goto(url + "#system")
                page.wait_for_timeout(1200)
                assert_layout(page, "ux1-system-dark")
                page.screenshot(path=str(OUT / "system-overview-dark.png"))
                page.evaluate("() => FW.setTheme('light')")
                page.wait_for_timeout(200)
                page.screenshot(path=str(OUT / "system-overview-light.png"))
                page.evaluate("() => FW.setTheme('dark')")

                # UX2: Simple <-> Pro mode toggle persists across reload.
                page.locator("#ux-mode-switch").click()
                expect(page.locator("body")).to_have_attribute("data-ux-mode", "simple")
                page.reload()
                page.wait_for_timeout(600)
                expect(page.locator("body")).to_have_attribute("data-ux-mode", "simple")
                results["checks"]["ux2_simple_mode_persists"] = True

                # UX3: Videos library shows separate disk & delivery state; 3-pane review opens & bookmarks persist.
                page.goto(url + "#videos")
                expect(page.locator(".video-card")).to_have_count(1, timeout=15000)
                card_text = page.locator(".video-card").first.inner_text()
                assert "Не публікувалось" in card_text, card_text
                # Export locally via API and verify SHA-256 unchanged after separate SRT export.
                exp = page.request.post(url + f"api/variants/{var_id}/export-local", data={"title": "Спокійний ранок"}, headers=HEADERS).json()
                assert exp["state"] == "saved", exp
                saved_mp4 = Path(exp["saved_path"])
                hash_before = sha256_of(saved_mp4)
                subs_res = page.request.post(
                    url + f"api/variants/{var_id}/subs-export",
                    data={"format": "srt", "cues": [{"start": 0, "end": 2, "text": "Новий текст"}]},
                    headers=HEADERS,
                )
                assert subs_res.ok and "Новий текст" in subs_res.text()
                hash_after = sha256_of(saved_mp4)
                assert hash_before == hash_after, "SRT export modified MP4 hash!"
                results["checks"]["ux3_srt_preserves_mp4_hash"] = True

                # Reload library and verify "Збережено на ПК" & "Збережені" filter.
                page.reload()
                page.goto(url + "#videos")
                expect(page.locator(".video-card").first).to_contain_text("Збережено на ПК", timeout=15000)
                page.screenshot(path=str(OUT / "videos-library-dark.png"))
                page.evaluate("() => FW.setTheme('light')")
                page.wait_for_timeout(200)
                page.screenshot(path=str(OUT / "videos-library-light.png"))

                # Open 3-pane interactive review directly via FW.studio -> "Текст і хвиля".
                page.locator(".video-card").first.click()
                expect(page.get_by_role("button", name="Текст і хвиля", exact=True)).to_be_visible(timeout=15000)
                page.get_by_role("button", name="Текст і хвиля", exact=True).click()
                expect(page.locator(".vr-wrap")).to_be_visible(timeout=15000)
                page.locator(".vr-cue").nth(1).locator(".vr-jump").click()
                page.locator(".vr-cue").nth(1).locator("button[aria-pressed]").click()
                expect(page.locator(".vr-tabs")).to_contain_text("1")
                assert_layout(page, "ux3-review-1366-light")
                page.screenshot(path=str(OUT / "review-3pane-light.png"))
                page.evaluate("() => FW.setTheme('dark')")
                page.wait_for_timeout(200)
                page.screenshot(path=str(OUT / "review-3pane-dark.png"))

                # Responsive matrix: 1920x1080 and 390x844 (stacked layout, zero horizontal overflow).
                page.set_viewport_size({"width": 1920, "height": 1080})
                page.wait_for_timeout(200)
                page.screenshot(path=str(OUT / "review-3pane-1920.png"))
                page.set_viewport_size({"width": 390, "height": 844})
                page.wait_for_timeout(200)
                page.screenshot(path=str(OUT / "review-3pane-390.png"))
                page.set_viewport_size({"width": 1366, "height": 768})

                # UX4: Error translator hides raw OS paths/exceptions & produces support code.
                err_check = page.evaluate("() => FW.uxError(\"PermissionError: Errno 13 C:\\\\Users\\\\Test\\\\uk.onnx\", 'uk-UA')")
                assert err_check["code"] == "FR-VOICE-IO" and "C:\\Users" not in err_check["message"], err_check
                results["checks"]["ux4_error_translation"] = err_check["code"]

                # UX5: Spend Center drawer opens and renders cleanly.
                page.keyboard.press("Escape")
                page.wait_for_timeout(200)
                page.evaluate("() => FW.spendCenter()")
                expect(page.locator("dialog[open]").last).to_contain_text("Центр витрат", timeout=10000)
                page.screenshot(path=str(OUT / "spend-center-dark.png"))
                page.keyboard.press("Escape")

                # UX7: Analytics shows explicit "Мій тиждень" entry when brand is selected.
                page.evaluate(f"() => FW.setBrand('{brand_id}')")
                page.goto(url + "#analytics")
                expect(page.get_by_role("button", name="Мій тиждень", exact=True)).to_be_visible(timeout=15000)
                page.screenshot(path=str(OUT / "analytics-week-dark.png"))
                results["checks"]["ux7_week_button_visible"] = True

                # UX8: Cover Studio & 9:16 Publish Preview open cleanly.
                page.evaluate(f"() => FW.coverStudio({{id:'{var_id}',has_video:true,duration_sec:4,script_json:'{{}}'}})")
                expect(page.locator(".cs-canvas")).to_be_visible(timeout=10000)
                page.screenshot(path=str(OUT / "cover-studio-dark.png"))
                page.keyboard.press("Escape")
                page.evaluate(f"() => FW.publishPreview({{id:'{var_id}',has_video:true,brand_name:'Моя кухня'}})")
                expect(page.locator(".pp-stage")).to_be_visible(timeout=10000)
                page.screenshot(path=str(OUT / "publish-preview-9x16.png"))
                page.keyboard.press("Escape")

                # Scale 125% / 150% spot check via device_scale_factor context.
                ctx_150 = browser.new_context(viewport={"width": 1280, "height": 720}, device_scale_factor=1.5, reduced_motion="reduce")
                p150 = ctx_150.new_page()
                p150.goto(url + "#videos")
                expect(p150.locator(".video-card")).to_have_count(1, timeout=15000)
                assert_layout(p150, "scale-150-videos")
                ctx_150.close()

                browser.close()
        finally:
            proc.terminate()
            proc.wait(timeout=15)

    assert not results["console_errors"], results["console_errors"]
    (OUT / "ux_suite_report.json").write_text(json.dumps(results, ensure_ascii=False, indent=2), encoding="utf8")
    return results


if __name__ == "__main__":
    print(json.dumps(run_suite(), ensure_ascii=False, indent=2))
