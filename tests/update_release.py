"""A buyer's farm through real versions: Setup over the previous release, an update by the feed, failures and the way back.

  update_release.py <folder made by update_kit.py>

Real cores work on a busy farm. The feed is a server of this PC that drops the line. Rows, results and links are compared
before and after. The window has its own check, update_window.py.
"""

import hashlib
import json
import os
import re
import shutil
import sqlite3
import subprocess
import sys
import tempfile
import threading
import time
from concurrent.futures import ThreadPoolExecutor
from contextlib import closing, contextmanager
from functools import partial
from http.server import SimpleHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

from playwright.sync_api import sync_playwright
from update_kit import BAD_BASE, BAD_START, FIRST, NEXT, PREVIOUS
from workbench_farm import HEADERS, environment, seed_full

TOKEN = "t" * 64


class Feed(SimpleHTTPRequestHandler):
    """Serves one version. Every download of a kit is cut in the middle until the server is told to stop doing it."""

    def do_GET(self):
        name = self.path.strip("/")
        body = (Path(self.directory) / name).read_bytes() if name else b""
        start = int((re.match(r"bytes=(\d+)-", self.headers.get("Range", "")) or [0, 0])[1])
        kit = name.endswith(".zip")
        self.server.asked.append((name, start))
        if kit and self.server.down:
            return self.connection.close()
        self.send_response(206 if start else 200)
        if start:
            self.send_header("Content-Range", f"bytes {start}-{len(body) - 1}/{len(body)}")
        self.send_header("Content-Length", str(len(body) - start))
        self.end_headers()
        if kit and self.server.cut:
            self.wfile.write(body[start : start + len(body) // 3])
            self.server.down = True
            return self.connection.close()
        self.wfile.write(body[start:])

    def log_message(self, *args):
        pass


@contextmanager
def feed(folder: Path, cut: bool = False):
    server = ThreadingHTTPServer(("127.0.0.1", 0), partial(Feed, directory=str(folder)))
    server.cut, server.down, server.asked = cut, False, []
    threading.Thread(target=server.serve_forever, daemon=True).start()
    try:
        yield server
    finally:
        server.shutdown()


@contextmanager
def core(program: Path, root: Path):
    """The core as the window starts it."""
    env = environment() | {"FACTORY_SHUTDOWN_TOKEN": TOKEN, "HTTPS_PROXY": "http://127.0.0.1:9", "HTTP_PROXY": "http://127.0.0.1:9", "NO_PROXY": "127.0.0.1,localhost"}
    proc = subprocess.Popen([program / "factory.exe", "ui", "--no-browser", "--root", root, "--addr", "127.0.0.1:0", "--package", program],
                            env=env, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, encoding="utf8")
    said = []
    try:
        while not (url := re.search(r"http://127\.0\.0\.1:\d+/", line := proc.stdout.readline())):
            assert line, "".join(said)
            said.append(line)
        threading.Thread(target=lambda: said.extend(proc.stdout), daemon=True).start()
        api = Api(url.group())
        yield api
        api.stop()
        proc.wait(timeout=25)
    finally:
        proc.kill()
        proc.wait()


class Api:
    def __init__(self, url: str):
        self.url, self.client = url, play.request.new_context()

    def get(self, path: str):
        return self.client.get(self.url + "api/" + path).json()

    def post(self, path: str, status: int = 200, **data):
        r = self.client.post(self.url + "api/" + path, data=data, headers=HEADERS)
        assert r.status == status or status == 200 and r.ok, (path, r.status, r.text())
        return r.json()

    def stop(self):
        self.client.post(self.url + "api/system/shutdown", headers=HEADERS | {"X-Factory-Token": TOKEN})

    def settle(self, limit: int = 60) -> dict:
        until = time.time() + limit
        while (v := self.get("updates"))["status"]["step"]:
            assert time.time() < until, v
            time.sleep(0.2)
        return v


def rows(file: Path) -> dict:
    """Every row of every table, without the journal of the scheduler and the health a working core writes."""
    out = {}
    with closing(sqlite3.connect(file)) as db:
        for (table,) in db.execute("SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY 1").fetchall():
            if table not in ("schema_migrations", "stage_leases", "runtime_state", "r7_next"):
                columns = [c[1] for c in db.execute(f"PRAGMA table_info({table})") if c[1] != "r7_note"]
                out[table] = sorted(map(repr, db.execute(f"SELECT {','.join(columns)} FROM {table}")))
    return {k: v for k, v in out.items() if v}


def files(*folders: Path) -> dict:
    return {str(f): hashlib.sha256(f.read_bytes()).hexdigest() for d in folders for f in sorted(d.rglob("*")) if f.is_file()}


def schema(file: Path) -> str:
    with closing(sqlite3.connect(file)) as db:
        return db.execute("SELECT max(version) FROM schema_migrations").fetchone()[0]


def lost(before: dict, after: dict) -> dict:
    return {t: (len(set(v) - set(after.get(t, []))), len(set(after.get(t, [])) - set(v))) for t, v in before.items() if v != after.get(t)}


class Buyer:
    """One installed copy: a program folder, a data folder beside it and a farm made by the previous release."""

    def __init__(self, kits: Path, home: Path, start: str = PREVIOUS):
        self.kits, self.program, self.root = kits, home / "Мої програми" / "Frankenstein", home / "Мої програми" / "Frankenstein-data"
        shutil.copytree(kits / "programs" / start, self.program)
        self.db = self.root / "data/factory.db"
        with core(self.program, self.root) as api:
            seed_full(self.root, api.client, api.url)
            (self.root / "data/profiles/field").mkdir(parents=True, exist_ok=True)
            (self.root / "data/profiles/field/session").write_text("cookie", encoding="utf8")

    def setup(self, version: str) -> None:
        """Setup replaces the program and leaves the data alone."""
        shutil.copytree(self.kits / "programs" / version, self.program, dirs_exist_ok=True)

    def work(self) -> dict:
        return files(self.root / "data/shots", self.root / "data/profiles")

    def address(self, url: str) -> None:
        (self.root / "config/updates.json").write_text(json.dumps({"feed": url}), encoding="utf8")

    def prepare(self, api: Api, version: str) -> dict:
        api.post("updates/check")
        offer = api.settle()["offer"]
        assert offer and offer["version"] == version and offer["changes"][0] == f"Зміни версії {version}", offer
        assert offer["cost"]["fits"] and offer["cost"]["download"] > 1e6, offer
        api.post("updates/prepare", version=version)
        return api.settle()

    def pause(self, api: Api) -> None:
        api.post("updates/pause")
        for _ in range(50):
            if api.get("updates")["pause"]["armed"]:
                break
            time.sleep(0.1)
        api.post("run", 409, dry_run=True)  # nothing new starts now

    def switch(self) -> tuple:
        """What the window does after the core has stopped; without a window the switch starts the core alone."""
        name = self.root / "updates/journal.json"
        plan = json.loads(name.read_text(encoding="utf8"))
        assert plan["phase"] == "ready" and plan.pop("shell").endswith("Frankenstein.exe"), plan
        name.write_text(json.dumps(plan), encoding="utf8")
        helper = self.root / "updates/helper/factory.exe"
        done = subprocess.run([helper, "update", "switch", "--root", self.root, "--patience", "20s"], capture_output=True, encoding="utf8", env=environment(), check=False)
        return done.returncode, json.loads(name.read_text(encoding="utf8")), done.stderr


def through_setup(kits: Path, home: Path) -> str:
    """The previous release has no updater: Setup replaces the files, the first start protects the database."""
    b = Buyer(kits, home)
    was, work, old = rows(b.db), b.work(), schema(b.db)
    b.setup(FIRST)
    with core(b.program, b.root) as api:
        now = schema(b.db)
        assert now > old and api.get("health")["release"] == FIRST, now
        assert not lost(was, rows(b.db)) and b.work() == work, lost(was, rows(b.db))
        copies = [c for c in sorted((b.root / "backups").glob("factory_*.db")) if schema(c) == old]  # the first is of an empty farm
        assert copies and not lost(was, rows(copies[-1])), copies
    return f"Setup {PREVIOUS} -> {FIRST}: база {old[:4]} -> {now[:4]}, таблиць звірено {len(was)}, копія до міграції є"


def through_feed(kits: Path, home: Path) -> str:
    """0.3.0 to 0.4.0 over a line that breaks, then back to 0.3.0 with the work of 0.4.0."""
    b = Buyer(kits, home)
    b.setup(FIRST)
    with feed(kits / "feed" / NEXT, cut=True) as server:
        with core(b.program, b.root) as api:
            b.address(server_url := f"http://127.0.0.1:{server.server_address[1]}")
        with core(b.program, b.root) as api:
            got = b.prepare(api, NEXT)
            assert "Завантажене збережено" in got["status"]["error"] and not got["prepared"], got["status"]
        server.cut = server.down = False
        with core(b.program, b.root) as api:  # the program was closed, the line is back
            v = api.get("updates")
            assert v["offer"]["cost"]["download"] < json.loads((kits / "feed" / NEXT / "release.json").read_text(encoding="utf8"))["kit"]["size"], v["offer"]
            api.post("updates/prepare", version=NEXT)
            v = api.settle()
            assert v["prepared"]["version"] == NEXT, v
            assert any(start > 0 for name, start in server.asked), server.asked
            assert not schema(b.db).endswith("_r7_next.sql"), "the farm is migrated before the switch"
            b.pause(api)
            api.post("updates/resume")
            assert not api.get("updates")["pause"]["on"]
            b.pause(api)
        was, work = rows(b.db), b.work()
        code, story, error = b.switch()
        assert (code, story["phase"]) == (0, "done"), (story, error)
        assert not lost(was, rows(b.db)) and b.work() == work, lost(was, rows(b.db))
        new = schema(b.db)
        with core(b.program, b.root) as api:
            v = api.get("updates")
            assert v["installed"] == NEXT and v["last"]["phase"] == "done" and v["previous"] == FIRST, v
            api.post("brands", name="Після оновлення", slug="later", market_country="UA", niche="x", language="uk-UA")
            api.post("updates/back")
            v = api.settle()
            assert v["prepared"] and v["prepared"]["kind"] == "back", v
            b.pause(api)
        was = rows(b.db)
        code, story, error = b.switch()
        assert (code, story["phase"], story["to"]) == (0, "done", FIRST), (story, error)
        assert not lost(was, rows(b.db)) and b.work() == work
        with core(b.program, b.root) as api:
            assert api.get("health")["release"] == FIRST and any(x["slug"] == "later" for x in api.get("brands"))
        assert server_url
    return f"{FIRST} -> {NEXT} після обриву й перезапуску: база {new[:4]}, черга та прив’язки збігаються. Повернення до {FIRST} зберегло нову роботу"


def failures(kits: Path, home: Path) -> str:
    """A bad signature, a broken kit, a migration that does not fit and a version that stops on the farm."""
    b = Buyer(kits, home)
    b.setup(FIRST)
    with core(b.program, b.root):
        pass
    bad = home / "bad"
    shutil.copytree(kits / "feed" / NEXT, bad)
    text = (bad / "release.json").read_text(encoding="utf8")
    (bad / "release.json").write_text(text.replace("Друга зміна", "Чужа зміна"), encoding="utf8")
    was, program = rows(b.db), files(b.program)
    with feed(bad) as server:
        b.address(f"http://127.0.0.1:{server.server_address[1]}")
        with core(b.program, b.root) as api:
            api.post("updates/check")
            assert "підпис" in (v := api.settle())["status"]["error"] and not v["offer"], v
            (bad / "release.json").write_text(text, encoding="utf8")
            kit = next(bad.glob(f"Frankenstein-{NEXT}.zip"))
            raw = bytearray(kit.read_bytes())
            raw[len(raw) // 2] ^= 1
            kit.write_bytes(raw)
            v = b.prepare(api, NEXT)
            assert v["status"]["error"] and not v["prepared"], v
            single = next((kits / "feed" / BAD_BASE).glob("Frankenstein-Update-*.zip")).read_bytes()
            r = api.client.post(api.url + "api/updates/file", data=single[: len(single) // 2], headers=HEADERS)
            assert r.status == 422, r.text()
            r = api.client.post(api.url + "api/updates/file", data=single, headers=HEADERS)
            assert r.ok and r.json()["offer"]["version"] == BAD_BASE, r.text()
            api.post("updates/prepare", version=BAD_BASE)
            v = api.settle()
            assert "нічого не змінено" in v["status"]["error"] and not v["prepared"], v
            single = next((kits / "feed" / BAD_START).glob("Frankenstein-Update-*.zip")).read_bytes()
            api.client.post(api.url + "api/updates/file", data=single, headers=HEADERS)
            api.post("updates/prepare", version=BAD_START)
            assert (v := api.settle())["prepared"], v
            b.pause(api)
        assert not lost(was, rows(b.db)) and files(b.program) == program
        old = schema(b.db)
        code, story, _ = b.switch()
        assert (code, story["phase"]) == (1, "returned") and "бракує бібліотеки" in story["reason"], story
        assert files(b.program) == program and schema(b.db) == old and not lost(was, rows(b.db)), lost(was, rows(b.db))
        with core(b.program, b.root) as api:
            v = api.get("updates")
            assert v["installed"] == FIRST and v["last"]["phase"] == "returned", v
    return "Чужий підпис, пошкоджений комплект, обрізаний файл, невдала міграція й невдалий запуск: програма, база, черга ті самі"


def another_disk(kits: Path, home: Path) -> str:
    """The copy of an older version comes back on another computer: a new farm, no keys and no sessions."""
    b = Buyer(kits, home / "old")
    with core(b.program, b.root) as api:
        api.post("backup")
    copy = max((b.root / "backups").glob("factory_*.db"))
    was = rows(copy)
    root, program = home / "new" / "Frankenstein-data", kits / "programs" / FIRST
    with core(program, root) as api:
        (root / "backups").mkdir(exist_ok=True)
        shutil.copyfile(copy, root / "backups" / copy.name)
        said = api.post("maintenance/backup/restore", name=copy.name)
        assert "Автопілот вимкнено" in said["message"], said
        got = rows(root / "data/factory.db")
        accounts = lost(was, got).pop("platform_accounts")
        assert list(lost(was, got)) == ["platform_accounts"] and accounts[0] == accounts[1] == 3, lost(was, got)
        assert not api.get("autopilot")["enabled"]
        sessions = [a["session_status"] for a in api.get("accounts") if a["publish_mode"] == "camoufox"]
        assert sessions and "ACTIVE" not in sessions and "Увійдіть знову" in said["message"], (sessions, said)
        assert not (root / ".env.vault").exists() and not (root / "data/profiles/field").exists()
    return f"Копія {PREVIOUS} на іншому носії відкрита у {FIRST}: таблиць {len(was)}, канали просять увійти: {len(sessions)}, профілів і ключів немає"


if __name__ == "__main__":
    kits = Path(sys.argv[1]).resolve()
    todo = [f for f in (through_setup, through_feed, failures, another_disk) if len(sys.argv) < 3 or f.__name__ in sys.argv[2:]]
    if len(todo) > 1:  # one process for each: Playwright belongs to one thread
        with ThreadPoolExecutor(2) as pool:
            ended = list(pool.map(lambda f: subprocess.run([sys.executable, "-X", "utf8", __file__, str(kits), f.__name__], env=os.environ, check=False), todo))
        sys.exit(max(e.returncode for e in ended))
    with sync_playwright() as play, tempfile.TemporaryDirectory(prefix="r7-", ignore_cleanup_errors=True) as tmp:
        began = time.time()
        print(todo[0](kits, Path(tmp)), f"({time.time() - began:.0f} с)")
