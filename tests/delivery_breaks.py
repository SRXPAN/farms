"""Delivery is broken on purpose: the real factory.exe, a stand-in for the browser and a local receiver instead of a platform.

  delivery_breaks.py                 the list of breaks, about a minute
  delivery_breaks.py --minutes 60    one farm works alone with its autopilot and is killed again and again

The receiver counts every video it was given, so the question "was it sent twice" has one answer that does not depend on
the database of the farm. Nothing leaves the machine: the browser is never started and every other address is closed.
A run of hours here says nothing about seven days with a real channel, it only shows the time it has really taken.
"""

import argparse
import json
import random
import shutil
import subprocess
import sys
import tempfile
import threading
import time
from collections import Counter
from contextlib import contextmanager
from datetime import UTC, datetime, timedelta
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

import editorial_pilot as pilot
from workbench_farm import BASE, EXE, database, environment, insert, stamp

CLOSED = "http://127.0.0.1:9"
ENV = {"HTTP_PROXY": CLOSED, "HTTPS_PROXY": CLOSED, "NO_PROXY": "127.0.0.1,localhost", "DISK_MIN_FREE_GB": "1"}

# The stand-in keeps the order of the real adapter: the account first, then the question to the core, then one click.
STAND = '''import json, sys, time, urllib.request
from pathlib import Path
home = Path(__file__).parent
req = json.loads(sys.stdin.buffer.read())
def say(o): print(json.dumps(o), flush=True)
def end(ok, **data):
    out = {"type": "result", "ok": ok, "data": data}
    if not ok: out.update(error_code="NEEDS_HUMAN", error_reason="ACTION_REQUIRED")
    say(out); sys.exit(0 if ok else 1)
def step(label): say({"type": "event", "job_id": req["job_id"], "stage": "publisher", "status": "RUNNING", "progress_pct": 50, "step_label": label, "timestamp": "2026-01-01T00:00:00Z"})
if req.get("dry_run"): end(True, status="OK", version="stand-in")
p = req["payload"]
note = Path(p["profile"]) / "signed.json"
if p["action"] == "login":
    note.write_text(json.dumps(p["expected_handle"])); end(True, status="ACTIVE")
mode = json.loads((home / "plan.json").read_text()).get(req["job_id"], "ok")
if mode == "expired" or not note.exists(): end(False, status="ACTION_REQUIRED", error_code="AUTH_EXPIRED")
if json.loads(note.read_text()) != p["expected_handle"]: end(False, status="ACTION_REQUIRED", error_code="ACCOUNT_MISMATCH")
def tell(kind):
    body = json.dumps({"kind": kind, "id": req["job_id"], "handle": p["expected_handle"], "visibility": p["visibility"], "size": Path(p["video"]).stat().st_size}).encode()
    return json.loads(urllib.request.build_opener(urllib.request.ProxyHandler({})).open((home / "receiver.txt").read_text(), body, timeout=20).read())
if mode == "wait_before": tell("waiting"); time.sleep(8)
step("publish_commit")
for _ in range(100):
    if (Path(req["workdir"]) / "approved").is_file(): break
    time.sleep(0.05)
else: end(False, status="ACTION_REQUIRED", error_code="SELECTOR_CHANGED")
link = tell("post")["url"]
if mode == "hang": time.sleep(600)
if mode == "lost": sys.exit(3)
end(True, status="PUBLISHED", published_url=link)
'''


class Receiver:
    """The only place that knows what was really sent."""

    def __init__(self):
        self.posts, self.waiting, hub = [], [], self

        class Handler(BaseHTTPRequestHandler):
            def do_POST(self):
                got = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
                (hub.posts if got["kind"] == "post" else hub.waiting).append(got)
                answer = json.dumps({"url": hub.link(got["id"])}).encode()
                self.send_response(200)
                self.end_headers()
                self.wfile.write(answer)

            def log_message(self, *_):
                pass

        self.server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        self.url = f"http://127.0.0.1:{self.server.server_port}/"
        threading.Thread(target=self.server.serve_forever, daemon=True).start()

    @staticmethod
    def link(pub: str) -> str:
        return "https://www.youtube.com/shorts/" + pub[-11:].rjust(11, "x")

    def sent(self, pub: str) -> int:
        return sum(p["id"] == pub for p in self.posts)


class Farm:
    def __init__(self, root: Path, receiver: Receiver, **extra):
        self.root, self.receiver, self.extra, self.proc, self.api, self.plan, self.count = root, receiver, extra, None, None, {}, 0
        shutil.copytree(BASE / "config", root / "config")
        shutil.copytree(BASE / "data/assets/fonts", root / "data/assets/fonts")
        shutil.copyfile(BASE / ".env.example", root / ".env")
        self.stand = root / "adapters/publisher/camoufox_browser"
        (self.stand / ".venv").mkdir(parents=True)
        manifest = json.loads((BASE / "adapters/publisher/camoufox_browser/adapter.json").read_text(encoding="utf8"))
        manifest["entry_command"] = [sys.executable, str(self.stand / "stand.py")]
        (self.stand / "adapter.json").write_text(json.dumps(manifest), encoding="utf8")
        (self.stand / "stand.py").write_text(STAND, encoding="utf8")
        (self.stand / "receiver.txt").write_text(receiver.url)
        self.behave()
        (root / "temp").mkdir(exist_ok=True)
        (root / "temp/video.mp4").write_bytes(b"stand-in video" * 100)

    def behave(self, **plan) -> None:
        self.plan |= plan
        (self.stand / "plan.json").write_text(json.dumps(self.plan))

    def start(self) -> None:
        self.proc = subprocess.Popen([EXE, "ui", "--addr", "127.0.0.1:0", "--no-browser"], cwd=self.root, env=environment() | ENV | self.extra,
                                     stdout=subprocess.PIPE, encoding="utf8")
        self.api = pilot.Client(self.proc.stdout.readline().split()[2])

    def kill(self) -> None:
        """Like a lost mains supply: no goodbye."""
        self.proc.kill()
        self.proc.wait(timeout=10)
        self.proc.stdout.close()

    def restart(self) -> None:
        self.kill()
        self.start()

    def channel(self, brand: str, name: str) -> str:
        made = self.api.call("POST", "/api/accounts", {"brand_id": brand, "platform": "youtube", "handle": "@" + name})
        with database(self.root) as db:
            db.execute("UPDATE platform_accounts SET posting_window_start='00:00',posting_window_end='24:00',max_posts_per_day=200,account_status='ACTIVE' WHERE id=?", (made["id"],))
        self.connect(made["id"])
        return made["id"]

    def connect(self, account: str) -> None:
        got = self.api.call("POST", f"/api/accounts/{account}/publisher", {"publish_mode": "camoufox", "proxy_env_key": "", "default_visibility": "private"})
        assert not got.get("error"), got
        self.login(account)

    def login(self, account: str) -> None:
        got = self.api.call("POST", f"/api/accounts/{account}/login")
        assert not got.get("error"), got
        self.api.idle()
        assert self.account(account) == "ACTIVE", (self.account(account), self.api.call("GET", "/api/run"))

    def slot(self, brand: str, account: str, minutes: float = -1) -> str:
        """One approved video with its place in the plan."""
        self.count += 1
        key, ts = f"{self.count:04d}{random.randrange(10**7):07d}", stamp(datetime.now(UTC))
        both = {"created_at": ts, "updated_at": ts}
        with database(self.root) as db:
            insert(db, "sources", id="src_" + key, url="topic://" + key, origin_platform="topic", external_id=key, status="CLIPPED", **both)
            insert(db, "source_clips", id="clip_" + key, source_id="src_" + key, start_ms=0, end_ms=20000, status="READY", **both)
            insert(db, "variants", id="var_" + key, clip_id="clip_" + key, brand_id=brand, recipe_id="r", language="uk-UA", script_json='{"hook_text":"Тест"}',
                   status="READY", video_path="temp/video.mp4", **both)
            insert(db, "publications", id="pub_" + key, variant_id="var_" + key, account_id=account, platform="youtube", status="SCHEDULED",
                   scheduled_at=stamp(datetime.now(UTC) + timedelta(minutes=minutes)), **both)
        return "pub_" + key

    def account(self, key: str) -> str:
        with database(self.root) as db:
            return db.execute("SELECT session_status FROM platform_accounts WHERE id=?", (key,)).fetchone()[0]

    def post(self, key: str) -> dict:
        with database(self.root) as db:
            row = db.execute("SELECT status,commit_point_reached,error_code,post_url FROM publications WHERE id=?", (key,)).fetchone()
        return dict(zip(("status", "commit", "code", "url"), row, strict=True))

    def go(self, *pubs: str) -> list:
        out = [self.api.call("POST", f"/api/publications/{p}/publish", {"visibility": "private"}) for p in pubs[:1]]
        return [*out, self.api.idle()]

    def due(self) -> str:
        """The same pass the timetable makes, from a second process."""
        done = subprocess.run([EXE, "publish", "--due"], cwd=self.root, env=environment() | ENV, capture_output=True, encoding="utf8", timeout=120, check=False)
        return (done.stdout + done.stderr).strip()

    def resolve(self, pub: str, action: str, verified: bool = True, **more) -> dict:
        return self.api.call("POST", f"/api/publications/{pub}/resolve", {"action": action, "verified": verified} | more)


def until(check, seconds: float = 20) -> None:
    end = time.monotonic() + seconds
    while not check():
        assert time.monotonic() < end, "не дочекались"
        time.sleep(0.05)


@contextmanager
def farm(**extra):
    with tempfile.TemporaryDirectory(prefix="breaks_", ignore_cleanup_errors=True) as tmp:
        f = Farm(Path(tmp).resolve(), Receiver(), **extra)
        f.start()
        try:
            yield f, f.api.call("POST", "/api/brands", {"name": "Ліхтар", "slug": "lamp", "market_country": "UA", "niche": "Пояснення", "language": "uk-UA"})["id"]
        finally:
            f.kill()


def breaks(f: Farm, brand: str) -> None:
    hub = f.receiver
    a, b = f.channel(brand, "lamp.a"), f.channel(brand, "lamp.b")

    plain = f.slot(brand, a)
    f.go(plain)
    assert f.post(plain)["status"] == "PUBLISHED" and hub.sent(plain) == 1, (f.post(plain), f.api.call("GET", "/api/run"))
    print("ok      звичайне відправлення: 1", flush=True)

    # The platform has the video, the answer about it was lost.
    lost, next_ = f.slot(brand, a), f.slot(brand, a)
    f.behave(**{lost: "lost"})
    f.go(lost)
    assert (f.post(lost)["status"], f.post(lost)["commit"], hub.sent(lost)) == ("ACTION_REQUIRED", 1, 1), f.post(lost)
    f.due()
    assert hub.sent(lost) == 1 and hub.sent(next_) == 0, "канал із невідомою відповіддю має чекати"
    assert f.resolve(lost, "retry", verified=False).get("error"), "повтор без звірки"
    assert f.resolve(lost, "confirm", url=hub.link(lost), visibility="private").get("ok")
    f.login(a)
    f.due()
    assert f.post(lost)["status"] == "PUBLISHED" and hub.sent(lost) == 1 and hub.sent(next_) == 1, (f.post(lost), f.post(next_))
    print("ok      втрачена відповідь: звірка, підтвердження, повторів 0, черга пішла далі", flush=True)

    # The mains is lost after the click and before the answer.
    cut, other = f.slot(brand, a), f.slot(brand, b)
    f.behave(**{cut: "hang"})
    f.api.call("POST", f"/api/publications/{cut}/publish", {"visibility": "private"})
    until(lambda: hub.sent(cut) == 1)
    f.restart()
    f.due()
    assert f.post(cut)["status"] == "ACTION_REQUIRED" and hub.sent(cut) == 1, f.post(cut)
    assert f.post(other)["status"] == "PUBLISHED" and hub.sent(other) == 1, "інший канал не має чекати"
    assert f.resolve(cut, "confirm", url=hub.link(cut), visibility="private").get("ok")
    f.login(a)
    print("ok      обрив після відправлення: повторів 0, інший канал працює", flush=True)

    # The mains is lost before the click. Nobody can know that from outside, so a person is asked here as well.
    early = f.slot(brand, a)
    f.behave(**{early: "wait_before"})
    f.api.call("POST", f"/api/publications/{early}/publish", {"visibility": "private"})
    until(lambda: any(w["id"] == early for w in hub.waiting))
    f.restart()
    f.due()
    assert f.post(early)["status"] == "ACTION_REQUIRED" and hub.sent(early) == 0, f.post(early)
    f.behave(**{early: "ok"})
    assert f.resolve(early, "retry").get("ok")
    f.login(a)
    f.due()
    assert f.post(early)["status"] == "PUBLISHED" and hub.sent(early) == 1, f.post(early)
    print("ok      обрив до відправлення: після звірки надіслано 1 раз", flush=True)

    # Somebody else is signed in to the profile.
    wrong, fine = f.slot(brand, a), f.slot(brand, b)
    signed = f.root / "data/profiles" / a / "signed.json"
    signed.write_text('"@somebody.else"')
    f.due()
    assert (f.post(wrong)["status"], f.post(wrong)["code"], hub.sent(wrong)) == ("ACTION_REQUIRED", "ACCOUNT_MISMATCH", 0), f.post(wrong)
    assert hub.sent(fine) == 1 and all(p["handle"] == ("@lamp.b" if p["id"] in (other, fine) else "@lamp.a") for p in hub.posts)
    f.login(a)
    assert f.resolve(wrong, "retry").get("ok")
    f.due()
    assert hub.sent(wrong) == 1, f.post(wrong)
    print("ok      чужий профіль: надіслано 0, після правильного входу 1", flush=True)

    # The session is over.
    old = f.slot(brand, a)
    f.behave(**{old: "expired"})
    f.due()
    assert (f.post(old)["code"], f.account(a), hub.sent(old)) == ("AUTH_EXPIRED", "ACTION_REQUIRED", 0), f.post(old)
    f.behave(**{old: "ok"})
    f.due()
    assert hub.sent(old) == 0, "без входу нічого не надсилається"
    f.login(a)
    assert f.resolve(old, "retry").get("ok")
    f.due()
    assert hub.sent(old) == 1
    print("ok      прострочена сесія: надіслано 0, після входу 1", flush=True)

    # The owner pauses the channel while the upload is on its way to the last click.
    held = f.slot(brand, b)
    f.behave(**{held: "wait_before"})
    f.api.call("POST", f"/api/publications/{held}/publish", {"visibility": "private"})
    until(lambda: any(w["id"] == held for w in hub.waiting))
    paused = f.api.call("POST", f"/api/brands/{brand}/status", {"status": "PAUSED"})
    assert not paused.get("error"), paused
    f.api.idle()
    assert hub.sent(held) == 0 and f.post(held)["commit"] == 0, f.post(held)
    f.api.call("POST", f"/api/brands/{brand}/status", {"status": "ACTIVE"})
    f.login(b)
    print("ok      зупинка бренду під час завантаження: надіслано 0", flush=True)

    moved(f, brand, a, b)
    restored(f, brand, b)
    twice = {k: n for k, n in Counter(p["id"] for p in hub.posts).items() if n > 1}
    assert not twice, twice
    print(f"ok      приймач: {len(hub.posts)} відео, повторів 0", flush=True)


def restored(f: Farm, brand: str, account: str) -> None:
    """A copy is older than the last posts. Its queue still holds one of them, another had only lost its sign-in."""
    hub = f.receiver
    again = f.slot(brand, account)
    f.behave(**{again: "expired"})
    f.due()
    assert (f.post(again)["code"], hub.sent(again)) == ("AUTH_EXPIRED", 0), f.post(again)
    f.login(account)
    gone, later = f.slot(brand, account), f.slot(brand, account, minutes=600)
    made = f.api.call("POST", "/api/backup")
    assert not (made or {}).get("error"), made
    f.api.idle()
    f.behave(**{again: "ok"})
    assert f.resolve(again, "retry").get("ok")
    said = f.due()
    links = {p: f.post(p)["url"] for p in (gone, again)}
    assert hub.sent(gone) == hub.sent(again) == 1 and all(links.values()), (said, links)
    names = sorted(p.name for p in (f.root / "backups").glob("factory_*.db"))
    back = f.api.call("POST", "/api/maintenance/backup/restore", {"name": names[-1]})
    assert back.get("ok"), back
    f.login(account)
    for p, link in links.items():
        assert f.post(p) == {"status": "PUBLISHED", "commit": 1, "code": None, "url": link}, f.post(p)
        assert f.resolve(p, "retry").get("error"), "повтор уже надісланого відео"
    f.due()
    assert hub.sent(gone) == hub.sent(again) == 1, "після відновлення з копії відео надіслано вдруге"
    assert f.post(later)["status"] == "SCHEDULED", f.post(later)
    print("ok      відновлення з копії: надіслане лишилося надісланим, повторів 0", flush=True)


def moved(f: Farm, brand: str, a: str, b: str) -> None:
    """A person moves a post to another day while the running pass uploads the one before it."""
    first, second = f.slot(brand, a, minutes=-5), f.slot(brand, b)
    f.behave(**{first: "wait_before"})
    run = subprocess.Popen([EXE, "publish", "--due"], cwd=f.root, env=environment() | ENV, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, encoding="utf8")
    until(lambda: any(w["id"] == first for w in f.receiver.waiting))
    with database(f.root) as db:
        at = db.execute("SELECT scheduled_at FROM publications WHERE id=?", (second,)).fetchone()[0]
    day = (datetime.now(UTC) + timedelta(days=3)).strftime("%Y-%m-%dT12:00")
    new = f.api.call("POST", f"/api/publications/{second}/reschedule", {"local": day, "expected_at": at})
    assert new.get("scheduled_at"), new
    said = run.communicate(timeout=120)[0]
    f.due()
    with database(f.root) as db:
        got = db.execute("SELECT status,scheduled_at FROM publications WHERE id=?", (second,)).fetchone()
    assert f.receiver.sent(first) == 1 and f.receiver.sent(second) == 0 and got == ("SCHEDULED", new["scheduled_at"]), (said, got)
    print("ok      перенесення під час чужого завантаження: за старим часом надіслано 0", flush=True)


def main() -> None:
    args = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    args.add_argument("--minutes", type=float, default=0)
    args.add_argument("--out", type=Path, default=BASE / "temp/r8/alone")
    a = args.parse_args()
    if a.minutes:
        import delivery_alone

        return delivery_alone.run(a.minutes, a.out)
    with farm() as (f, brand):
        breaks(f, brand)


if __name__ == "__main__":
    main()
