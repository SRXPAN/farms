"""Run with the publisher adapter's Python and installed Edge (Windows). No live channels."""

import json
import os
import shutil
import sqlite3
import subprocess
import tempfile
from contextlib import closing
from datetime import UTC, datetime, timedelta
from pathlib import Path

from devices_smoke_helper import check_devices_tab, seed_devices
from playwright.sync_api import expect, sync_playwright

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


def check_policies(page, tabs, root):
    """Selectors are saved immediately; a topic inherits until it has its own value."""

    def stored(table):
        with closing(sqlite3.connect(root / "data/factory.db")) as db:
            return db.execute(
                f"SELECT target_duration_preset,cta_rotation_mode,auto_approve_policy FROM {table}"
            ).fetchone()

    tabs[0].click()
    expect(page.locator(".zero-touch")).to_contain_text("тем на автопілоті 0")
    tabs[1].click()
    brand = page.locator("#brands-table .policy select")
    expect(brand).to_have_count(3)
    assert [brand.nth(i).input_value() for i in range(3)] == [
        "short_40s",
        "ratio_80_20",
        "manual",
    ]
    brand.nth(1).select_option("always")
    expect(page.locator(".toast", has_text="Збережено").first).to_be_visible()
    assert stored("brands") == ("short_40s", "always", "manual")
    tabs[4].click()
    topic = page.locator(".topic-item .policy select")
    expect(topic.nth(1)).to_have_value("")
    expect(topic.nth(1).locator("option").first).to_contain_text("У кожному ролику")
    topic.nth(0).select_option("rewards_70s")
    expect(page.locator(".toast", has_text="Збережено").last).to_be_visible()
    expect(topic.nth(0)).to_be_enabled()
    assert stored("topics") == ("rewards_70s", None, None)
    topic.nth(0).select_option("")
    expect(topic.nth(0)).to_be_enabled()
    expect(topic.nth(0)).to_have_value("")
    assert stored("topics") == (None, None, None)
    print("Policy selectors and Zero-Touch OK", flush=True)


def check_badges(page, tabs):
    tabs[2].click()
    table = page.locator("#variants-table")
    expect(table.locator(".badge:text-is('CTA')")).to_have_attribute("title", "https://example.com/?utm_content=var_0")
    expect(table.locator(".badge:text-is('QC FAIL')")).to_have_attribute("title", "Звук занадто тихий")
    expect(table.locator(".badge:text-is('QC PASS')")).to_have_count(1)
    expect(table.locator(".badge:text-is('Organic')")).to_have_count(5)
    print("QC and CTA badges OK", flush=True)


def exercise(page, url, root):
    errors = []
    page.on("pageerror", lambda e: errors.append(str(e)))
    page.on("console", lambda msg: errors.append(msg.text) if msg.type == "error" else None)
    page.on("requestfailed", lambda r: errors.append((r.url, r.failure)))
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
        page.wait_for_selector("#doctor-list .dot", timeout=70000)
        tabs = page.locator(".tabs button").all()
        assert len(tabs) == 7
        expect(page.locator("#config-kv")).to_contain_text("0013_feeds.sql")
        expect(page.locator("#config-kv")).to_contain_text("vcs.modified")
        for tab, selector in zip(
            tabs,
            [
                "#autopilot button",
                "#accounts-table table",
                "#channels form",
                "#calendar .slot",
                ".topic-item",
                "#metrics svg",
                "#devices-table table",
            ],
        ):
            tab.click()
            page.wait_for_selector(selector)
            page.set_viewport_size({"width": 390, "height": 844})
            assert page.locator("html").evaluate("e => e.scrollWidth <= e.clientWidth"), tab.inner_text()
            page.set_viewport_size({"width": 1280, "height": 800})
            print(tab.inner_text(), "OK", flush=True)
        check_policies(page, tabs, root)
        check_badges(page, tabs)
        tabs[5].click()
        assert page.locator(".kpis strong").first.inner_text() == "1"
        page.locator(".clicks input").fill("27")
        page.locator(".clicks button").click()
        expect(page.locator(".kpis strong").nth(4)).to_have_text("27")
        page.get_by_text("Скинути паузу", exact=True).click()
        page.wait_for_selector("#metrics .badge:text('HEALTHY')")
        page.locator("#metrics select").select_option(index=1)
        tabs[4].click()
        page.wait_for_selector(".topic-item button:text('Редагувати кадрівку')")
        page.locator(".topic-item button:text('Редагувати кадрівку')").click()
        page.wait_for_selector("#story-editor[open] .scene")
        expect(page.locator(".scene select").first).to_have_value("shot_0")
        page.keyboard.press("Escape")
        page.locator(".topic-item summary").click()
        page.wait_for_selector(".topic-item li")
        tabs[3].click()
        assert page.locator("#calendar .slot").count() == 4
        for label in ["Confirm Manual (URL)", "Allow Retry", "Cancel Slot"]:
            expect(page.locator("#publications-table").get_by_text(label, exact=True)).to_be_visible()
        page.get_by_text("7 днів →", exact=True).click()
        page.wait_for_selector("#calendar .timeline .empty")
        tabs[2].click()
        page.locator(".channel-form input[type=url]").fill("https://youtube.com/@sample")
        page.locator(".channel-form button").click()
        page.locator("#channels tbody button").first.click()
        page.wait_for_selector("#channels .badge:text('PAUSED')")
        page.locator("#channels .danger").click()
        page.wait_for_selector("#channels .empty")
        page.locator("#variants-table button").first.click()
        page.wait_for_selector("#story-editor[open] .scene")
        assert page.locator(".scene").count() == 6
        page.locator(".scene select").first.select_option("shot_6")
        page.locator(".story-fields input").fill("A new view of the city")
        page.locator("#story-editor footer button").click()
        page.wait_for_selector("#story-editor[open]", state="hidden")
        expect(page.locator("#run-summary")).to_contain_text("остання задача", timeout=180000)
        result = page.locator("#run-summary").inner_text()
        print(result, flush=True)
        assert "rendered=1" in result and "exported=0" in result, result
        expect(page.locator("#variants-table .badge:text-is('REVIEW_BUFFER')")).to_have_count(1)
        expect(page.locator("#variants-table .badge:text-is('MUTATED')")).to_have_count(1)
        expect(page.locator("#variants-table .badge:text-is('QC PASS')")).to_have_count(2)
        tabs[3].click()
        page.wait_for_selector(".review button")
        page.locator("#variant-list li").first.click()
        page.wait_for_selector("#preview .cues li")
        expect(page.locator("#preview video")).to_have_js_property("readyState", 4)
        expect(page.locator("#preview video")).to_have_js_property("error", None)
        expect(page.locator("#preview video")).to_have_js_property("videoWidth", 1080)
        assert "A new view" in page.locator("#preview").inner_text()
        expect(page.locator("#preview .badge:text-is('QC PASS')")).to_be_visible()
        expect(page.locator("#preview .badge:text-is('Organic')")).to_be_visible()
        page.locator("#preview button:text('Редагувати кадрівку')").click()
        expect(page.locator(".scene select").first).to_have_value("shot_6")
        page.locator(".scene textarea").first.fill(
            "The old city is changing and you can feel it in every street of the map."
        )
        page.locator(".story-fields textarea").fill("The old city on foot")
        page.locator("#story-editor footer button").click()
        expect(page.locator("#preview")).to_contain_text("The old city on foot", timeout=180000)
        expect(page.locator("#preview video")).to_have_js_property("readyState", 4)
        expect(page.locator("#preview video")).to_have_js_property("videoHeight", 1920)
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
        page.locator("#publications-table").get_by_text("Cancel Slot", exact=True).click()
        expect(page.locator("#publications-table")).to_contain_text("CANCELLED")
        print("Review rerender, preview and cancel slot OK", flush=True)
        check_devices_tab(page, tabs, root)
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
