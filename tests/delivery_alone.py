"""One farm delivers alone with its real autopilot while its power is cut again and again. Started by delivery_breaks.py --minutes N.

The person who answers the questions of the farm is played by this script: it looks into the receiver, as an owner looks into
the channel, and never repeats what is already there. That is a test of the machine and not the manual approval of R8.2.
"""

import json
import random
import subprocess
import time
from collections import Counter
from datetime import UTC, datetime
from pathlib import Path

from delivery_breaks import Farm, database, farm

MODES = ("ok",) * 16 + ("lost", "lost", "expired", "hang", "wait_before")
AUTO = {"AUTOPILOT_ENABLED": "true", "AUTOPILOT_TICK_SEC": "30"}


def memory(pid: int) -> int:
    """Megabytes of the working set, as the task manager shows them."""
    text = subprocess.run(["tasklist", "/FI", f"PID eq {pid}", "/FO", "CSV", "/NH"], capture_output=True, encoding="utf8", errors="replace", check=False).stdout
    digits = "".join(c for c in text.rsplit('","', 1)[-1] if c.isdigit())
    return int(digits or 0) // 1024


def waiting(f: Farm) -> list:
    with database(f.root) as db:
        return db.execute("SELECT id FROM publications WHERE status IN ('ACTION_REQUIRED','NEEDS_HUMAN')").fetchall()


def owner(f: Farm, seen: Counter) -> None:
    """What a careful person does with every question of the farm."""
    for (pub,) in waiting(f):
        there = f.receiver.sent(pub) > 0
        f.behave(**{pub: "ok"})
        more = {"url": f.receiver.link(pub), "visibility": "private"} if there else {}
        if f.resolve(pub, "confirm" if there else "retry", **more).get("ok"):
            seen["confirmed" if there else "sent again after a look"] += 1

    # A channel waits for its sign-in even after the last question is answered, and a busy farm may refuse the first try.
    with database(f.root) as db:
        closed = [r[0] for r in db.execute("SELECT id FROM platform_accounts WHERE session_status='ACTION_REQUIRED'")]
    for account in closed:
        seen["sign-ins"] += 1
        if not (f.api.call("POST", f"/api/accounts/{account}/login") or {}).get("error"):
            f.api.idle()


def statuses(f: Farm) -> dict:
    with database(f.root) as db:
        return dict(db.execute("SELECT status,count(*) FROM publications GROUP BY status").fetchall())


def run(minutes: float, out: Path) -> None:
    out.mkdir(parents=True, exist_ok=True)
    seed, seen, sizes, began = 8, Counter(), [], datetime.now(UTC)
    random.seed(seed)
    with farm(**AUTO) as (f, brand):
        channels = [f.channel(brand, f"lamp.{n}") for n in "abc"]
        end, step = time.monotonic() + minutes * 60, 40 / len(channels)
        slots = [f.slot(brand, channels[i % 3], minutes=(20 + i * step) / 60) for i in range(int((minutes * 60 - 60) / step))]
        homes = {p: "@lamp." + "abc"[i % 3] for i, p in enumerate(slots)}
        f.behave(**{p: random.choice(MODES) for p in slots})
        planned = Counter(f.plan[p] for p in slots)
        cut, copy, look = time.monotonic() + 150, time.monotonic() + 60, 0.0
        restored, first = False, ""
        while time.monotonic() < end or (statuses(f).get("SCHEDULED") and time.monotonic() < end + 600):
            now = time.monotonic()
            if now > cut:
                f.restart()
                seen["power cuts"] += 1
                cut = now + random.uniform(90, 240)
            if now > copy:
                got = f.api.call("POST", "/api/backup") or {}
                seen["copies" if not got.get("error") else "copies refused"] += 1
                first = first or max(p.name for p in (f.root / "backups").glob("factory_*.db"))
                copy = now + 300
            if first and not restored and now > end - minutes * 30:  # halfway the farm returns to its oldest copy
                got = f.api.call("POST", "/api/maintenance/backup/restore", {"name": first})
                if got.get("ok"):
                    restored, seen["restored from a copy"] = True, 1
                    f.api.call("POST", "/api/autopilot", {"action": "on"})
            if now > look:
                owner(f, seen)
                sizes.append(memory(f.proc.pid))
                (out / "now.json").write_text(json.dumps({"minutes": round((datetime.now(UTC) - began).total_seconds() / 60, 1), "sent": len(f.receiver.posts), "seen": seen, "status": statuses(f)}))
                look = now + 20
            time.sleep(1)
        owner(f, seen)
        with database(f.root) as db:
            healthy = db.execute("PRAGMA quick_check").fetchone()[0]
        sent = Counter(p["id"] for p in f.receiver.posts)
        report = {
            "from": began.isoformat(timespec="seconds"), "to": datetime.now(UTC).isoformat(timespec="seconds"),
            "observed_minutes": round((datetime.now(UTC) - began).total_seconds() / 60, 1), "asked_minutes": minutes,
            "posts": len(slots), "planned_faults": planned, "events": seen, "status": statuses(f), "sent": len(sent),
            "sent_twice": [p for p, n in sent.items() if n > 1], "never_sent": [p for p in slots if p not in sent],
            "wrong_channel": [p["id"] for p in f.receiver.posts if p["handle"] != homes[p["id"]]],
            "quick_check": healthy, "memory_mb": {"first": sizes[0], "last": sizes[-1], "most": max(sizes)}, "real_platforms": 0, "person": "played by the script",
        }
    (out / "report.json").write_text(json.dumps(report, ensure_ascii=False, indent=1), encoding="utf8")
    print(json.dumps(report, ensure_ascii=False, indent=1))
    assert not report["sent_twice"] and not report["wrong_channel"] and not report["never_sent"] and healthy == "ok", "див. звіт"
