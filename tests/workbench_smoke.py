"""Run with the publisher adapter's Python and installed Edge (Windows). No live channels."""

import json
import os
import re
import shutil
import sqlite3
import subprocess
import tempfile
from contextlib import closing
from datetime import UTC, datetime, timedelta
from pathlib import Path

import workbench_canvas as canvas
import workbench_layout as checks
from devices_smoke_helper import (
    check_badges,
    check_channels,
    check_donor_channel,
    check_phone,
    check_policies,
    replace_first_shot,
    seed_devices,
)
from playwright.sync_api import expect, sync_playwright
from workbench_canvas import node, open_node
from workbench_layout import open_mode

BASE = Path(__file__).resolve().parents[1]
KOKORO_DIR = os.getenv("FARMS_KOKORO_DIR")


def stamp(dt):
    return dt.isoformat(timespec="milliseconds").replace("+00:00", "Z")


def seed(root, client, url):
    def post(path, **data):
        response = client.post(url + "api/" + path, data=data, headers={"X-Factory-UI": "1"})
        assert response.ok, response.text()
        return response.json()["id"]

    b = post(
        "brands",
        name="Field Notes",
        slug="field",
        market_country="US",
        niche="Cities",
        language="en-US",
    )
    a = post("accounts", brand_id=b, platform="youtube", handle="@field")
    t = post("topics", brand_id=b, query="City walks")
    now = datetime.now(UTC)
    ts = stamp(now)
    source = "src_" + t
    media = root / "data" / "shots"
    media.mkdir()
    ff = BASE / "tools/ffmpeg/ffmpeg.exe"
    subprocess.run(
        [
            ff,
            "-loglevel",
            "error",
            "-f",
            "lavfi",
            "-i",
            "testsrc2=size=640x360:rate=30",
            "-t",
            "3",
            str(media / "shot.mp4"),
            "-frames:v",
            "1",
            str(media / "thumb.jpg"),
        ],
        check=True,
    )
    with closing(sqlite3.connect(root / "data/factory.db")) as db, db:
        db.execute(
            "INSERT INTO sources(id,url,origin_platform,external_id,status,created_at,updated_at) "
            "VALUES(?,?,'topic',?,'CLIPPED',?,?)",
            (source, "topic://" + t, t, ts, ts),
        )
        ids = [f"shot_{i}" for i in range(8)]
        for shot in ids:
            video = media / (shot + ".mp4")
            os.link(media / "shot.mp4", video)
            db.execute(
                "INSERT INTO topic_shots(id,topic_id,file_path,thumb_path,duration_ms,is_clean,created_at,source_url) "
                "VALUES(?,?,?,?,3000,1,?,'fixture')",
                (shot, t, str(video), str(media / "thumb.jpg"), ts),
            )
        db.execute("UPDATE topic_shots SET thumb_path='retired.jpg' WHERE id='shot_7'")
        story = {
            "topic_id": t,
            "shot_ids": ids[:6],
            "angle_title": "A quieter city",
            "hook_text": "Why is this street so quiet?",
            "caption_text": "Explore the city on foot",
            "scenes": [
                {
                    "shot": i + 1,
                    "narration": "The new city is alive and you can feel it in every street of the map.",
                }
                for i in range(6)
            ],
        }
        for i, status in enumerate(["PUBLISHED", "EXPORTED", "ACTION_REQUIRED", "SCHEDULED", None, None]):
            v = f"var_{i}"
            db.execute(
                "INSERT INTO source_clips(id,source_id,start_ms,end_ms,status,created_at,updated_at) "
                "VALUES(?,?,?,?,'READY',?,?)",
                (v, source, i, i + 1, ts, ts),
            )
            db.execute(
                "INSERT INTO variants(id,clip_id,brand_id,recipe_id,language,script_json,status,created_at,updated_at) "
                "VALUES(?,?,?,'topic_autopilot','en-US',?,?,?,?)",
                (v, v, b, json.dumps(story), "READY" if status else "MUTATED", ts, ts),
            )
            if status:
                db.execute(
                    "INSERT INTO publications(id,variant_id,account_id,platform,scheduled_at,status,published_at,"
                    "created_at,updated_at,studio_visibility) VALUES(?,?,?,'youtube',?,?,?,?,?,?)",
                    (
                        "pub_" + v,
                        v,
                        a,
                        stamp(now + timedelta(days=i)),
                        status,
                        ts if not i else None,
                        ts,
                        ts,
                        "public" if not i else None,
                    ),
                )
        db.execute("UPDATE variants SET video_path=? WHERE id='var_0'", (str(media / "shot.mp4"),))
        db.execute("UPDATE variants SET cover_path=? WHERE id='var_2'", (str(media / "thumb.jpg"),))
        db.execute("UPDATE variants SET storyboard_hold=1 WHERE id='var_4'")
        db.execute(
            "UPDATE variants SET cta_applied=1,resolved_offer_url='https://example.com/?utm_content=var_0',"
            "qc_status='PASSED' WHERE id='var_0'"
        )
        db.execute(
            "UPDATE variants SET qc_status='FAILED',qc_report=? WHERE id='var_2'",
            (json.dumps({"reasons": ["Звук занадто тихий"]}),),
        )
        db.execute(
            "INSERT INTO topic_angles(id,topic_id,angle_title,variant_id,used_at) "
            "VALUES('angle',?,'Hidden streets','var_0',?)",
            (t, ts),
        )
        for i in range(10):
            db.execute(
                "INSERT INTO publication_metrics(publication_id,views,likes,comments,clicks,collected_at) "
                "VALUES('pub_var_0',?,99,17,12,?)",
                (123 * (i + 1), stamp(now - timedelta(days=9 - i))),
            )
        db.execute("UPDATE platform_accounts SET health_status='COOLDOWN',zero_view_streak=3")
    seed_devices(root, ts)


def exercise(page, url, root):
    errors = []
    page.on("pageerror", lambda e: errors.append(str(e)))
    page.on("console", lambda msg: errors.append(msg.text) if msg.type == "error" else None)
    # Closing a player cancels its read of an in-memory blob. It never reaches the server, and
    # the videos themselves are checked by readyState and error below. Everything else is a failure.
    page.on(
        "requestfailed",
        lambda r: None
        if r.url.startswith("blob:") and "ERR_ABORTED" in str(r.failure)
        else errors.append((r.url, r.failure)),
    )
    page.on(
        "request",
        lambda r: errors.append("external request") if not r.url.startswith((url, "blob:" + url)) else None,
    )
    page.on(
        "response",
        lambda r: errors.append((r.url, r.status)) if r.status >= 400 else None,
    )
    page.on("dialog", lambda d: d.accept())
    page.set_default_timeout(12000)
    try:
        page.goto(url)
        page.wait_for_selector("#health.ok, #health.warn, #health.bad", timeout=70000)
        links = page.locator("#nav a")
        assert links.evaluate_all("l => l.map(a => a.dataset.view)") == ["canvas", "videos", "analytics", "system"]
        expect(page.locator("#view-canvas")).to_be_visible()
        canvas.check_canvas(page, root)
        checks.check_theme_toggle(page)
        checks.check_modes(page, root)
        check_policies(page, root)
        check_badges(page)
        checks.check_drafts(page)
        checks.check_money(page)
        checks.check_calendar(page)
        check_donor_channel(page)

        open_mode(page, "analytics")
        expect(page.locator("#view-analytics .kpi strong").first).to_have_text("1")
        page.locator("#view-analytics .clicks-inline input").fill("27")
        page.locator("#view-analytics .clicks-inline button").click()
        expect(page.locator("#view-analytics .kpi", has_text="Кліки").locator("strong")).to_have_text("27")
        page.locator("#view-analytics select").first.select_option(index=1)
        open_mode(page, "canvas")
        panel = open_node(page, "analytics")
        expect(panel).to_contain_text("27")
        panel.get_by_role("button", name="Зняти паузу").click()
        page.locator("dialog.drawer.confirm[open] button.primary").click()
        expect(panel).to_contain_text("Охоплення в нормі")

        # Storyboard draft from the script node, a real local voice-over and montage.
        assert page.evaluate("FW.human('GTA 6 · ACTION_REQUIRED')") == "GTA 6 · Потрібна ваша дія"
        panel = open_node(page, page.locator(".node.topic").get_attribute("data-node"))
        expect(panel).to_contain_text("Чернетки кадрівки")
        panel.locator("summary", has_text="Історія сюжетів").click()
        expect(panel).to_contain_text("Hidden streets")
        panel = open_node(page, "script")
        panel.get_by_role("button", name="Редагувати кадрівку").first.click()
        drawer = page.locator("dialog.drawer[open]")
        drawer.locator(".scene-card").first.wait_for()
        assert drawer.locator(".scene-card").count() == 6
        expect(drawer).to_contain_text("Чернетка кадрівки")
        expect(drawer.locator("img[src*='/media/shot/shot_0/thumb']")).to_be_visible()
        replace_first_shot(drawer, "shot_6")
        drawer.locator("input[name=hook_text]").fill("A new view of the city")
        drawer.locator(".drawer-footer button[type=submit]").click()
        expect(drawer).to_be_hidden()
        expect(page.locator(".node.stage.working").first).to_be_visible()
        expect(page.locator(".wire.flow").first).to_be_attached()
        expect(page.locator(".node.stage.working")).to_have_count(0, timeout=180000)
        panel = open_node(page, "render")
        expect(panel).to_contain_text("Завершено")
        expect(panel.locator(".mini-info strong", has_text="A new view")).to_be_visible()
        panel.locator(".mini-play").click()
        expect(panel.locator(".mini-frame video")).to_have_js_property("readyState", 4)
        expect(panel.locator(".mini-cues .cues li").first).to_be_visible()
        panel.locator(".mini-frame video").evaluate("v => v.pause()")
        print("Storyboard -> voice -> montage seen live on the canvas, inline 9:16 player OK", flush=True)

        open_mode(page, "videos")
        gallery = page.locator("#view-videos")
        expect(gallery.locator("[data-badge='qc-pass']")).to_have_count(2)
        expect(gallery.locator("[data-badge='organic']")).to_have_count(5)
        expect(gallery.locator(".badge", has_text="Чекає перевірки")).to_have_count(1)
        gallery.get_by_text("A new view").first.click()
        studio = page.locator("dialog.drawer[aria-label='Студія відео'][open]")
        studio.locator(".cues li").first.wait_for()
        expect(studio.locator("video")).to_have_js_property("readyState", 4)
        expect(studio.locator("video")).to_have_js_property("error", None)
        expect(studio.locator("video")).to_have_js_property("videoWidth", 1080)
        studio.locator("button", has_text="Редагувати кадрівку").click()
        ed = page.locator("dialog.drawer[aria-label='Редактор кадрівки'][open]")
        ed.locator(".scene-card").first.wait_for()
        ed.locator(".scene-card textarea").first.fill(
            "The old city is changing and you can feel it in every street of the map."
        )
        ed.locator("textarea[name=caption_text]").fill("The old city on foot")
        ed.locator(".drawer-footer button[type=submit]").click()
        expect(ed).to_be_hidden()
        expect(studio).to_contain_text("The old city on foot", timeout=180000)
        expect(studio.locator("video")).to_have_js_property("readyState", 4)
        expect(studio.locator("video")).to_have_js_property("videoHeight", 1920)
        studio.locator("button[aria-label='Закрити']").click()
        expect(studio).to_be_hidden()

        with closing(sqlite3.connect(root / "data/factory.db")) as db:
            assert db.execute("SELECT status FROM variants WHERE id='var_5'").fetchone() == ("MUTATED",)
            assert db.execute("SELECT count(*) FROM publications").fetchone() == (4,)
            manifest, qc = db.execute("SELECT render_manifest,qc_status FROM variants WHERE id='var_4'").fetchone()
            edit = json.loads(manifest)
            expected = "kokoro" if KOKORO_DIR else "piper"
            assert edit["tts_engine"] == expected and edit["voice"] and len(edit["cuts"]) >= 6
            print("Local", expected, edit["voice"], "+ FFmpeg ·", qc, "· cuts", len(edit["cuts"]), flush=True)
            assert qc == "PASSED" and edit["cuts"][0]["shot_id"] == "shot_6"
            file = db.execute("SELECT video_path FROM variants WHERE id='var_4'").fetchone()[0]
            frames = subprocess.check_output([
                BASE / "tools/ffmpeg/ffprobe.exe", "-v", "error", "-select_streams", "v:0",
                "-show_entries", "stream=nb_frames", "-of", "csv=p=0", file,
            ])
            assert int(frames) == edit["cuts"][-1]["end_frame"], (frames, edit["cuts"][-1])

        # The quality node approves the video in place.
        open_mode(page, "canvas")
        panel = open_node(page, "qc")
        panel.get_by_role("button", name="Схвалити").first.click()
        expect(panel).to_contain_text("Нових відео на перевірку немає")
        with closing(sqlite3.connect(root / "data/factory.db")) as db:
            assert db.execute("SELECT status FROM variants WHERE id='var_4'").fetchone() == ("READY",)
        # ACTION_REQUIRED is resolved from the node that stopped.
        panel = open_node(page, "outbox")
        panel.locator(".trouble").get_by_role("button", name="Вирішити").click()
        page.locator("dialog.drawer[open]").get_by_text("Скасувати слот", exact=True).click()
        page.locator("dialog.drawer.confirm[open] button.danger").click()
        expect(panel.locator(".trouble")).to_have_count(0)
        expect(node(page, "outbox")).not_to_have_class(re.compile("tone-bad"))
        print("Approve and cancel slot from the inspector OK", flush=True)
        check_phone(page, root)
        check_channels(page, root)
        checks.check_ukrainian_brand(page, root)
    finally:
        print("Browser errors and failed requests:", errors, flush=True)
    assert not errors


def main(root):
    shutil.copytree(BASE / "config", root / "config")
    shutil.copytree(BASE / "data/assets/fonts", root / "data/assets/fonts")
    shutil.copytree(BASE / "tools/models/piper", root / "tools/models/piper", copy_function=os.link)
    if KOKORO_DIR:
        models = root / "tools/models/kokoro"
        models.mkdir()
        for name in ("kokoro-v1.0.onnx", "voices-v1.0.bin"):
            shutil.copyfile(Path(KOKORO_DIR) / name, models / name)
    for folder in ["mutator/tts", "renderer/ffmpeg_stable_ts"]:
        src = BASE / "adapters" / folder
        target = root / "adapters" / folder
        target.mkdir(parents=True)
        manifest = json.loads((src / "adapter.json").read_text(encoding="utf8"))
        manifest["entry_command"] = [str(src / ".venv/Scripts/python.exe"), str(src / "main.py")]
        (target / "adapter.json").write_text(json.dumps(manifest), encoding="utf8")
    shutil.copyfile(BASE / ".env.example", root / ".env")
    env = dict(
        os.environ,
        AUTOPILOT_ENABLED="false",
        TELEGRAM_BOT_TOKEN="",
        TELEGRAM_CHAT_ID="",
        TTS_PROVIDER="local",
        HARDWARE_DEVICE="cpu",
        FFMPEG_ENCODER="libx264",
        LLM_PROVIDER="lmstudio",
        LLM_ROUTING_MODE="single",
        LLM_BASE_URL="http://127.0.0.1:1/v1",
        LLM_API_KEY="",
        LLM_MODEL="offline",
        UV_OFFLINE="1",
    )
    env["PATH"] = str(BASE / "tools/ffmpeg") + os.pathsep + env["PATH"]
    proc = subprocess.Popen(
        [BASE / "bin/factory.exe", "ui", "--addr", "127.0.0.1:0", "--no-browser"],
        cwd=root,
        env=env,
        stdout=subprocess.PIPE,
        encoding="utf8",
    )
    try:
        url = proc.stdout.readline().split()[2]
        assert url.startswith("http://127.0.0.1:")
        again = subprocess.run(
            [
                BASE / "bin/factory.exe",
                "ui",
                "--addr",
                url.split("/")[2],
                "--no-browser",
            ],
            cwd=root,
            env=env,
            capture_output=True,
            encoding="utf8",
            timeout=10,
            check=True,
        )
        assert url in again.stdout and "уже запущено" in again.stdout
        print("Reopen OK", flush=True)
        with sync_playwright() as pw:
            browser = pw.chromium.launch(channel="msedge", headless=True)
            page = browser.new_page()
            seed(root, page.request, url)
            exercise(page, url, root)
            browser.close()
    finally:
        proc.terminate()
        proc.wait(timeout=10)


if __name__ == "__main__":
    (BASE / ".cache").mkdir(exist_ok=True)
    with tempfile.TemporaryDirectory(dir=BASE / ".cache") as tmp:
        main(Path(tmp))
