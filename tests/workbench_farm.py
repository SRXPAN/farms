"""An isolated farm for the Workbench tests: temporary root, offline settings, strict browser journal."""

import json
import os
import shutil
import sqlite3
import subprocess
from contextlib import closing, contextmanager
from datetime import UTC, datetime, timedelta
from pathlib import Path

BASE = Path(__file__).resolve().parents[1]
FFMPEG = BASE / "tools/ffmpeg/ffmpeg.exe"
EXE = Path(os.environ.get("FACTORY_TEST_EXE") or BASE / "bin/factory.exe")  # another build of the same tree
HEADERS = {"X-Factory-UI": "1"}


def stamp(dt: datetime) -> str:
    return dt.isoformat(timespec="milliseconds").replace("+00:00", "Z")


def ffmpeg(*args) -> None:
    subprocess.run([FFMPEG, "-loglevel", "error", "-y", *map(str, args)], check=True)


@contextmanager
def database(root: Path):
    with closing(sqlite3.connect(root / "data/factory.db", timeout=10)) as db, db:
        yield db


def insert(db, table: str, **values) -> None:
    marks = ",".join("?" * len(values))
    db.execute(f"INSERT INTO {table}({','.join(values)}) VALUES({marks})", tuple(values.values()))


def environment() -> dict:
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
        USERPROFILE=str(BASE / ".cache/test-home"),  # films are never saved to the real «Videos» of this person
    )
    env.pop("FRANKENSTEIN_ROOT", None)  # otherwise the tested program opens the working farm
    env["PATH"] = str(BASE / "tools/ffmpeg") + os.pathsep + env["PATH"]
    return env


@contextmanager
def running(root: Path, prepare=None, **extra):
    """Starts factory.exe in an empty root and yields its address. prepare adds adapters and models, extra the environment."""
    shutil.copytree(BASE / "config", root / "config")
    shutil.copytree(BASE / "data/assets/fonts", root / "data/assets/fonts")
    shutil.copyfile(BASE / ".env.example", root / ".env")
    if prepare:
        prepare(root)
    proc = subprocess.Popen(
        [EXE, "ui", "--addr", "127.0.0.1:0", "--no-browser"],
        cwd=root,
        env=environment() | {"USERPROFILE": str(root / "home")} | extra,
        stdout=subprocess.PIPE,
        encoding="utf8",
    )
    try:
        url = proc.stdout.readline().split()[2]
        assert url.startswith("http://127.0.0.1:")
        yield url
    finally:
        proc.terminate()
        proc.wait(timeout=10)


def watch(page, url: str) -> list:
    """Collects console errors, failed requests, bad statuses and any request that leaves the machine."""
    errors = []
    page.on("pageerror", lambda e: errors.append(str(e)))
    page.on("console", lambda msg: errors.append(msg.text) if msg.type == "error" else None)
    # Closing a player cancels its read of an in-memory blob. It never reaches the server, and
    # the videos themselves are checked by readyState and error. Everything else is a failure.
    page.on(
        "requestfailed",
        lambda r: None
        if r.url.startswith("blob:") and "ERR_ABORTED" in str(r.failure)
        else errors.append((r.url, r.failure)),
    )
    page.on(
        "request",
        lambda r: errors.append(("external", r.url)) if not r.url.startswith((url, "blob:" + url)) else None,
    )
    page.on("response", lambda r: errors.append((r.url, r.status)) if r.status >= 400 else None)
    page.on("dialog", lambda d: d.accept())
    page.set_default_timeout(12000)
    return errors


def poster(client, url: str):
    def post(path: str, **data):
        response = client.post(url + "api/" + path, data=data, headers=HEADERS)
        assert response.ok, (path, response.text())
        return response.json()["id"]

    return post


HOOKS = (
    "Why is this street so quiet?",
    "The map hides one more city",
    "Агенти вже пишуть код за вас",
    "Що ШІ робить, коли ви спите",
    "Rockstar changed the rules",
    "One walk, three cities",
)


def media(root: Path) -> Path:
    folder = root / "data/shots"
    folder.mkdir(parents=True)
    palette = ("0x1e293b:c1=0x0f766e", "0x312e2b:c1=0x9a6b3f", "0x111827:c1=0x1d4ed8")
    for i, colors in enumerate(palette):
        video = folder / f"v{i}.mp4"
        source = f"gradients=size=540x960:rate=30:speed=0.02:seed={i + 3}:c0={colors}"
        ffmpeg("-f", "lavfi", "-i", source, "-f", "lavfi", "-i", "sine=220", "-t", 3, "-pix_fmt", "yuv420p", video)
        ffmpeg("-i", video, "-frames:v", 1, folder / f"c{i}.jpg")
    screens = root / "logs/devices"
    screens.mkdir(parents=True, exist_ok=True)
    ffmpeg("-i", folder / "c2.jpg", screens / "screen.png")
    return folder


def seed_full(root: Path, client, url: str, extra: int = 0) -> None:
    """A busy farm with every kind of node and every kind of problem. extra adds more topics and channels."""
    post = poster(client, url)
    b1 = post("brands", name="Field Notes", slug="field", market_country="US", niche="Міста", language="en-US")
    b2 = post("brands", name="Техно Пульс", slug="pulse", market_country="UA", niche="Технології", language="uk-UA")
    channels = (
        (b1, "youtube", "@field.notes"),
        (b1, "tiktok", "@fieldnotes"),
        (b1, "instagram", "@field.gram"),
        (b2, "youtube", "@techpulse"),
        (b2, "tiktok", "@tech.pulse.ua"),
        (b2, "x", "@pulse_x"),
    )
    acc = {handle: post("accounts", brand_id=b, platform=p, handle=handle) for b, p, handle in channels}
    names = ((b1, "City walks at night"), (b1, "GTA 6"), (b2, "ШІ-агенти"))
    topics = [post("topics", brand_id=b, query=q) for b, q in names]
    for i in range(extra):
        post("topics", brand_id=b1, query=f"Дуже довга назва додаткової теми номер {i + 1}")
        post("channels", brand_id=b1, url=f"https://www.youtube.com/@donor_{i}", poll_interval_min=180)
    feeds = [
        post("feeds", brand_id=b2, provider="hackernews", target="ai", geo="US", poll_interval_min=180),
        post("feeds", brand_id=b1, provider="gamerpower", target="", geo="US", poll_interval_min=180),
    ]
    post("channels", brand_id=b1, url="https://www.youtube.com/@lexfridman", poll_interval_min=180)
    folder, now = media(root), datetime.now(UTC)
    ts = stamp(now)
    both = {"created_at": ts, "updated_at": ts}
    with database(root) as db:
        for k, topic in enumerate(topics):
            src = "src_" + topic
            insert(db, "sources", id=src, url="topic://" + topic, origin_platform="topic", external_id=topic, status="CLIPPED", **both)
            for i in range((14, 3, 22)[k]):
                file = folder / f"s{k}_{i}.mp4"
                os.link(folder / f"v{i % 3}.mp4", file)
                insert(
                    db, "topic_shots", id=f"shot_{k}_{i}", topic_id=topic, file_path=str(file), duration_ms=3000, is_clean=1,
                    thumb_path=str(folder / f"c{i % 3}.jpg"), created_at=ts, source_url="fixture",
                )
        db.execute("UPDATE topics SET autopilot_enabled=1,posts_per_day=2 WHERE id IN (?,?)", (topics[0], topics[2]))
        for i, hook in enumerate(HOOKS):
            topic, brand, key = topics[(0, 1, 2, 2, 1, 0)[i]], (b1, b1, b2, b2, b1, b1)[i], f"var_{i}"
            insert(db, "source_clips", id=key, source_id="src_" + topic, start_ms=i, end_ms=i + 1, status="READY", **both)
            script = {"topic_id": topic, "shot_ids": [], "angle_title": hook, "hook_text": hook, "caption_text": hook, "scenes": []}
            ready = {}
            if i < 5:
                out = folder / f"d{i}"
                out.mkdir()
                os.link(folder / f"v{i % 3}.mp4", out / "video.mp4")
                ready = {
                    "video_path": str(out / "video.mp4"), "cover_path": str(folder / f"c{i % 3}.jpg"), "duration_sec": 41,
                    "tts_duration_sec": 39, "qc_status": "FAILED" if i == 4 else "PASSED",
                    "qc_report": '{"reasons": ["Звук занадто тихий"]}' if i == 4 else "{}",
                    "render_manifest": '{"tts_engine": "piper", "voice": "x"}',
                }
            insert(
                db, "variants", id=key, clip_id=key, brand_id=brand, recipe_id="topic_autopilot", language="en-US",
                script_json=json.dumps(script), storyboard_hold=int(i == 5),
                status=("READY", "READY", "READY", "REVIEW_BUFFER", "REVIEW_BUFFER", "MUTATED")[i],
                created_at=stamp(now - timedelta(minutes=i)), updated_at=ts, **ready,
            )
        posts = (
            ("var_0", "@field.notes", "youtube", "PUBLISHED", -26),
            ("var_0", "@fieldnotes", "tiktok", "SCHEDULED", 5),
            ("var_1", "@field.notes", "youtube", "SCHEDULED", 22),
            ("var_2", "@techpulse", "youtube", "PUBLISHED", -30),
            ("var_2", "@tech.pulse.ua", "tiktok", "ACTION_REQUIRED", -1),
            ("var_2", "@pulse_x", "x", "EXPORTED", -2),
        )
        for i, (variant, handle, platform, status, hours) in enumerate(posts):
            at, done = stamp(now + timedelta(hours=hours)), status == "PUBLISHED"
            insert(
                db, "publications", id=f"pub_{i}", variant_id=variant, account_id=acc[handle], platform=platform, status=status,
                scheduled_at=at, published_at=at if done else None, studio_visibility="public" if done else None,
                error_code="CAPTCHA" if status == "ACTION_REQUIRED" else None, **both,
            )
        for i in range(10):
            for j, pub in enumerate(("pub_0", "pub_3")):
                insert(
                    db, "publication_metrics", publication_id=pub, views=(430 + 90 * j) * (i + 1), likes=99, comments=17, clicks=12,
                    collected_at=stamp(now - timedelta(days=9 - i)),
                )
        for handle in ("@field.notes", "@techpulse", "@tech.pulse.ua"):
            db.execute("UPDATE platform_accounts SET publish_mode='camoufox',session_status='ACTIVE' WHERE id=?", (acc[handle],))
        db.execute("UPDATE platform_accounts SET health_status='COOLDOWN',zero_view_streak=3 WHERE id=?", (acc["@techpulse"],))
        phones = (("dev_a", "Pixel-US-1", "Pixel 7", "US-NY", "ONLINE", 82, 34.5), ("dev_b", "Galaxy-UA-2", "Galaxy A54", "UA-KV", "OFFLINE", 11, 44.2))
        for key, label, model, geo, status, battery, heat in phones:
            insert(
                db, "android_devices", id=key, serial="SERIAL_" + key, label=label, model=model, android_version="14", geo_tag=geo,
                status=status, battery_pct=battery, temperature_c=heat, last_seen_at=ts, last_screenshot=str(root / "logs/devices/screen.png"), **both,
            )
        for handle in ("@fieldnotes", "@field.gram"):
            insert(db, "account_device_bindings", account_id=acc[handle], device_id="dev_a", app_package="com.example", **both)
            db.execute("UPDATE platform_accounts SET session_status='ACTIVE' WHERE id=?", (acc[handle],))
        for i in range(4):
            title = ("New open model beats benchmarks", "Free game of the week")[i % 2] + f" #{i}"
            insert(
                db, "feed_items", id=f"fi_{i}", feed_id=feeds[i % 2], brand_id=(b2, b1)[i % 2], external_id=str(i), title_fp=f"fp{i}",
                title=title, url=f"https://example.com/{i}", summary=title, published_at=ts, status="NEW", created_at=ts,
            )
