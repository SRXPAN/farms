"""A busy temporary farm for live checks of the Node Studio: the audit farm plus narration, VAD cuts,
render manifests, QC measurements and perceptual hashes. Run it with the publisher adapter's Python:

    .venv\\Scripts\\python.exe -X utf8 tests/workbench_studio_farm.py [factory.exe] [port]

It prints the address and serves until Ctrl+C. Nothing touches data/ of the real farm.
"""

import json
import os
import shutil
import subprocess
import sys
import tempfile
import time
from datetime import UTC, datetime, timedelta
from pathlib import Path

from playwright.sync_api import sync_playwright
from workbench_farm import (
    BASE,
    HEADERS,
    database,
    environment,
    ffmpeg,
    seed_full,
    stamp,
)

SPEECH = "aevalsrc='0.55*sin(2*PI*170*t)*(0.55+0.45*sin(2*PI*2.7*t))*lt(mod(t\\,3.1)\\,2.4)':s=22050:d=39"


def manifest(shots: list[str], cuts: list[list[int]]) -> str:
    edges, pos = [], 0
    for i, shot in enumerate(shots):
        end = pos + 4300 + 400 * (i % 3)
        edges.append({"shot_id": shot, "scene": i, "start_ms": pos, "end_ms": end, "loop": i == 4})
        pos = end
    return json.dumps({"mode": "multi_scene", "encoder": "libx264", "fps": 30, "script_model": "gemini-3.5-flash-lite",
                       "voice": "en_US-lessac-medium", "tts_engine": "piper", "requested_rate_pct": 0, "tts_seconds": 39,
                       "expected_ms": 39000, "vad_pause_ms": 300, "vad_cuts": cuts, "music_volume_pct": 22, "ducking": True,
                       "audio_assets": [{"kind": "music", "sha256": "0" * 64}], "cuts": edges,
                       "overlays_ms": {"meme": [3100, 5600], "overlay": [21000, 23200]}})


def report(ok: bool) -> str:
    checks = [
        {"name": "file", "ok": True, "detail": "файл 2310 КБ"},
        {"name": "resolution", "ok": True, "detail": "кадр 1080x1920, потрібно 1080x1920"},
        {"name": "duration", "ok": True, "detail": "тривалість 41.03 с, межі 20–58 с"},
        {"name": "audio", "ok": ok, "detail": "пік -1.2 дБ" if ok else "звук надто тихий, пік -31.0 дБ"},
        {"name": "opening", "ok": True, "detail": "чорний екран на старті 0.00 с"},
        {"name": "freeze", "ok": True, "detail": "зависання кадру ≥1 с · false"},
        {"name": "picture", "ok": True, "detail": "чорний екран 0.00 с"},
        {"name": "sync", "ok": True, "detail": "A/V 41.021 / 41.033 с, розбіжність на початку 0.000 с і в кінці 0.012 с"},
        {"name": "subtitles", "ok": True, "detail": "реплік у субтитрах: 38"},
    ]
    measure = {"peak_db": -1.2 if ok else -31.0, "mean_db": -16.4 if ok else -44.0, "lufs": -14.2 if ok else -38.5,
               "opening_black_sec": 0, "black_sec": 0, "frozen": False, "audio_sec": 41.021, "video_sec": 41.033,
               "start_gap_ms": 0, "end_gap_ms": 12, "has_audio": True, "width": 1080, "height": 1920}
    return json.dumps({"checked_at": stamp(datetime.now(UTC)), "limits": "short_40s · 20–58 с", "checks": checks,
                       "reasons": [] if ok else ["звук надто тихий, пік -31.0 дБ"], "duration_sec": 41.03, "measure": measure})


def draft(topic: str, story: dict, shots: list[str]) -> dict:
    """A script the maker can open: six scenes, six clean shots and a spoken length inside the limits."""
    lines = ["One walk can cross three cities, and most people never notice where the first one ends.",
             "The old quarter still keeps its narrow streets, so every step sounds louder here after midnight.",
             "Then the river appears, and the lights on the water make the second city look twice as big.",
             "Cross the long bridge slowly, because the best view opens only for a minute near the middle.",
             "On the other side the glass towers begin, and the quiet of the old town is suddenly gone.",
             "Three cities, one evening, one pair of shoes. Which part of this walk would you repeat tomorrow?"]
    clean = [shot for i, shot in enumerate(shots) if i % 6 != 5][:6]
    return {**story, "topic_id": topic, "angle_title": "One walk, three cities", "hook_text": "One walk, three cities",
            "caption_text": "Three cities in one evening walk", "shot_ids": clean,
            "scenes": [{"narration": t, "mood": "calm", "shot": i + 1} for i, t in enumerate(lines)]}


def enrich(root: Path) -> None:
    """Adds what the studios draw: narration, cuts, manifests, measurements and hashes."""
    with database(root) as db:
        topic = db.execute("SELECT id FROM topics WHERE query='City walks at night'").fetchone()[0]
        shots = [r[0] for r in db.execute("SELECT id FROM topic_shots WHERE topic_id=? ORDER BY id", (topic,))]
        base = 0x9F3C5A7E12B4D680
        for i, shot in enumerate(shots):
            flip = (1 << (i % 3)) if i % 5 == 1 else (0xFFFF << (i * 4 % 48))
            dh = f"{base ^ flip:016x}"
            db.execute("UPDATE topic_shots SET dhash=?, phash=?, duration_ms=?, is_clean=?, created_at=? WHERE id=?",
                       (dh, dh, 1200 if i % 7 == 3 else 2600 + 300 * (i % 4), 0 if i % 6 == 5 else 1,
                        stamp(datetime.now(UTC) - timedelta(minutes=60 - i)), shot))
        cuts = [[3150, 640], [9410, 520], [15800, 880], [24120, 410], [31900, 700]]
        scenes = [("Night changes the city.", "calm"), ("Streets empty out after ten.", "calm"),
                  ("Lights stay on for nobody.", "tense"), ("Then the trams come back.", "warm"),
                  ("And the city breathes again.", "warm"), ("Follow for the next walk.", "cta")]
        story = {"topic_id": topic, "angle_title": "Why is this street so quiet?", "hook_text": "Why is this street so quiet?",
                 "caption_text": "Night walk", "hashtags": ["#city", "#night"], "script_model": "gemini-3.5-flash-lite",
                 "scenes": [{"narration": t, "mood": m, "shot": i + 1} for i, (t, m) in enumerate(scenes)],
                 "shot_ids": shots[:6]}
        for i in range(5):
            db.execute("UPDATE variants SET render_manifest=?, qc_report=? WHERE id=?", (manifest(shots[:6], cuts), report(i != 4), f"var_{i}"))
        db.execute("UPDATE variants SET script_json=?, cta_applied=1 WHERE id='var_0'", (json.dumps(story),))
        db.execute("UPDATE variants SET script_json=? WHERE id='var_5'", (json.dumps(draft(topic, story, shots)),))
        started = stamp(datetime.now(UTC) - timedelta(days=2, hours=3))
        db.execute("UPDATE platform_accounts SET account_status='WARMING_UP', warmup_started_at=?, warmup_days=6 WHERE handle='@fieldnotes'", (started,))
    voice = root / "temp" / ("src_" + topic) / "var_0"
    voice.mkdir(parents=True, exist_ok=True)
    ffmpeg("-f", "lavfi", "-i", SPEECH, "-ac", "1", "-c:a", "pcm_s16le", voice / "narration.wav")


def serve(exe: Path, port: str, *, empty: bool = False, stop: Path | None = None) -> None:
    """Use only the temporary DB. Detach the two links non-recursively before cleaning our own tree."""
    root = Path(tempfile.mkdtemp(prefix="studio_farm_")).resolve()
    linked = []
    proc = None
    try:
        shutil.copytree(BASE / "config", root / "config")
        shutil.copytree(BASE / "data/assets/fonts", root / "data/assets/fonts")
        shutil.copyfile(BASE / ".env.example", root / ".env")
        for name in ("adapters", "tools"):
            link, target = root / name, BASE / name
            if os.name == "nt":
                # Both directories exist only as junction entries in this disposable root.
                import _winapi

                _winapi.CreateJunction(str(target.resolve()), str(link))
            else:
                link.symlink_to(target, target_is_directory=True)
            linked.append((link, target))
        env = dict(environment(), UV_NO_SYNC="1", PYTHONDONTWRITEBYTECODE="1")
        proc = subprocess.Popen([exe.resolve(), "ui", "--addr", "127.0.0.1:" + port, "--no-browser"], cwd=root,
                                env=env, stdout=subprocess.PIPE, encoding="utf8")
        line = proc.stdout.readline()
        url = f"http://127.0.0.1:{port}/"
        if url not in line or proc.poll() is not None:
            raise RuntimeError("The test farm did not acquire the requested port")
        if not empty:
            with sync_playwright() as p:
                client = p.request.new_context(extra_http_headers=HEADERS)
                seed_full(root, client, url)
                brands = client.get(url + "api/brands").json()
                brand = next(b["id"] for b in brands if b["slug"] == "field")
                for title in ("Night camera kit", "City map PDF"):
                    response = client.post(url + f"api/brands/{brand}/offers",
                                           data={"title": title, "url": "https://example.com/" + title.split()[0].lower()})
                    assert response.ok
                client.dispose()
            enrich(root)
        print("STUDIO FARM", "empty" if empty else "seeded", url, root, flush=True)
        while proc.poll() is None and not (stop and stop.exists()):
            try:
                proc.wait(timeout=0.4)
            except subprocess.TimeoutExpired:
                continue
    finally:
        if proc and proc.poll() is None:
            proc.terminate()
            proc.wait(timeout=10)
        for link, target in linked:
            if link.parent != root or link.resolve() != target.resolve():
                raise RuntimeError("Test link has changed")
            if os.name == "nt":
                link.rmdir()
            else:
                link.unlink()
        if root.parent == Path(tempfile.gettempdir()).resolve() and root.name.startswith("studio_farm_"):
            for left in range(20, -1, -1):  # a child of the stopped program may hold the folder a moment longer
                try:
                    shutil.rmtree(root)
                    break
                except PermissionError:
                    if not left:
                        raise
                    time.sleep(0.25)


def main() -> None:
    exe = Path(sys.argv[1]) if len(sys.argv) > 1 else BASE / "bin/factory.exe"
    port = sys.argv[2] if len(sys.argv) > 2 else "8091"
    serve(exe, port, empty="--empty" in sys.argv)


if __name__ == "__main__":
    main()
