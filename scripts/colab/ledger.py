"""What one approved order has already spent. The record is written BEFORE every call and never becomes shorter.

A batch has its own small limits, the order has one limit for all batches, restarts and servers. Two servers cannot
see each other, so their records meet only when `checkpoints.zip` of both is restored. Standard library only."""
from __future__ import annotations

import hashlib
import json
import os
import re
import time
import uuid
from pathlib import Path
from typing import Self

NAME = "ledger.jsonl"
KEYS = {"id", "order", "session", "event", "name", "at", "reserve", "ok"}
EVENTS = {"start", "end", "tick"}
MAX = 4 << 20


class Spent(ValueError):
    """The order may not start one more call."""


class Busy(ValueError):
    """Another run of the same order works beside this one."""


def number(order: dict) -> str:
    """One permission is one order. A changed list of jobs does not refill it, a new order needs a new name or new limits."""
    return hashlib.sha256(json.dumps(order, sort_keys=True).encode()).hexdigest()[:24]


def parse(raw: bytes) -> list[dict]:
    """Rows of a record. The last line may be cut by a power loss, any other damage stops the work."""
    if len(raw) > MAX:
        raise ValueError("Журнал замовлення завеликий")
    lines, out = raw.split(b"\n"), []
    for i, line in enumerate(lines):
        if not line.strip():
            continue
        try:
            row = json.loads(line)
            good = (isinstance(row, dict) and not set(row) - KEYS and row["event"] in EVENTS and re.fullmatch("[a-f0-9]{32}", row["id"])
                    and re.fullmatch("[a-f0-9]{24}", row["order"]) and re.fullmatch("[a-f0-9]{32}", row["session"]) and 0 <= float(row["at"]) < 1e7
                    and 0 <= float(row.get("reserve", 0)) < 1e7)
        except (ValueError, KeyError, TypeError):
            good = False
        if good:
            out.append(row)
        elif i < len(lines) - 1:
            raise ValueError("Журнал замовлення пошкоджено. Не починайте нових малюнків: скільки вже витрачено, невідомо")
    return out


def merge(path: Path, raw: bytes) -> int:
    """Add rows of another server. Nothing is taken away, so the larger spending always wins."""
    old = parse(path.read_bytes()) if path.is_file() else []
    known = {(r["id"], r["event"], r["at"]) for r in old}
    new = [r for r in parse(raw) if (r["id"], r["event"], r["at"]) not in known]
    if new:
        path.parent.mkdir(parents=True, exist_ok=True)
        tmp = path.with_suffix(".part")
        tmp.write_bytes(b"".join(json.dumps(r).encode() + b"\n" for r in [*old, *new]))
        os.replace(tmp, path)
    return len(new)


def grip(handle) -> None:
    """The system lets go of this lock itself when the process dies, so a crash never locks an order for good."""
    try:
        if os.name == "nt":
            import msvcrt

            msvcrt.locking(handle.fileno(), msvcrt.LK_NBLCK, 1)
        else:
            import fcntl

            fcntl.flock(handle, fcntl.LOCK_EX | fcntl.LOCK_NB)
    except OSError:
        raise Busy("Це замовлення вже виконується в іншому вікні. Дочекайтеся завершення партії") from None


class Ledger:
    """Opened once for a session. The clock runs while the server is connected, also between the batches."""

    def __init__(self, folder: Path, order: dict, clock=time.monotonic):
        self.path, self.order, self.clock = Path(folder) / NAME, number(order), clock
        self.images, self.seconds = int(order["max_images"]), float(order["max_minutes"]) * 60
        self.session, self.born, self.hold = uuid.uuid4().hex, clock(), None
        self.path.parent.mkdir(parents=True, exist_ok=True)
        self.known = any(r["order"] == self.order for r in self.rows())
        self.mark()

    def mark(self) -> None:
        """Record the time of the session, for example after a long loading of the model."""
        with self:
            pass

    def __enter__(self) -> Self:
        self.hold = self.path.with_suffix(".lock").open("ab")
        try:
            grip(self.hold)
        except Busy:
            self.hold.close()
            raise
        self.write("tick")
        return self

    def __exit__(self, *_):
        self.write("tick")
        self.hold.close()

    def rows(self) -> list[dict]:
        return parse(self.path.read_bytes()) if self.path.is_file() else []

    def write(self, event: str, **more) -> str:
        row = {"id": uuid.uuid4().hex, "order": self.order, "session": self.session, "event": event, "at": round(self.clock() - self.born, 3)} | more
        # A line cut by a power loss is closed first, so it cannot swallow the new one.
        cut = self.path.is_file() and self.path.stat().st_size and self.path.read_bytes()[-1:] != b"\n"
        if cut:
            kept = b"".join(json.dumps(r).encode() + b"\n" for r in self.rows())
            tmp = self.path.with_suffix(".part")
            tmp.write_bytes(kept)
            os.replace(tmp, self.path)
        with self.path.open("ab") as f:
            f.write(json.dumps(row).encode() + b"\n")
            f.flush()
            os.fsync(f.fileno())
        return row["id"]

    def state(self) -> dict:
        """Every started call counts, whatever became of it. A call without an end also costs the time reserved for it."""
        starts, ends, last, took = {}, {}, {}, []
        for r in self.rows():
            if r["order"] != self.order:
                continue
            if r["event"] == "start":
                starts[r["id"]] = r
            elif r["event"] == "end":
                ends[r["id"]] = r
            last[r["session"]] = max(last.get(r["session"], 0), float(r["at"]))
        lost = {k: r for k, r in starts.items() if k not in ends}
        drawn = {starts[k]["name"] for k, r in ends.items() if k in starts and r.get("ok")}
        for k, r in ends.items():
            if k in starts:
                took.append(float(r["at"]) - float(starts[k]["at"]))
        for r in lost.values():
            last[r["session"]] = max(last[r["session"]], float(r["at"]) + float(r["reserve"]))
        return {"calls": len(starts), "seconds": sum(last.values()), "lost": len(lost), "unknown": sorted({r["name"] for r in lost.values()} - drawn), "longest": max(took, default=0.0)}

    def why(self) -> str:
        """Why one more call may not start. Empty when it may."""
        s = self.state()
        if s["calls"] >= self.images:
            return f"Межу замовлення вичерпано: {s['calls']} із {self.images} викликів. Нові малюнки потребують нового дозволу"
        if s["seconds"] + s["longest"] >= self.seconds:
            return f"Час замовлення вичерпано: {s['seconds'] / 60:.1f} із {self.seconds / 60:.0f} хв з урахуванням найдовшого виклику"
        return ""

    def call(self, name: str, run, reserve: float):
        if self.hold is None or self.hold.closed:
            raise Busy("Замовлення не захоплено цією партією")
        if why := self.why():
            raise Spent(why)
        key = self.write("start", name=name, reserve=round(max(0.0, reserve), 3))
        try:
            data = run()
        except Exception:
            self.write("end", id=key, ok=False)  # it answered with an error: spent, but nothing is unknown
            raise
        self.write("end", id=key, ok=True)
        return data

    def outlook(self, missing: int) -> dict:
        """The forecast is a guess from finished calls. The guarantee is only what this record can refuse."""
        s = self.state()
        done = s["calls"] - s["lost"]
        return {"used_images": s["calls"], "max_images": self.images, "used_minutes": round(s["seconds"] / 60, 2), "max_minutes": self.seconds / 60,
                "unknown": s["unknown"], "stop": self.why(),
                "forecast_minutes": round(min(missing, self.images - s["calls"]) * s["longest"] / 60, 2) if done else None,
                "guarantee": f"Не більше {self.images} викликів з цим журналом. Розпочатий виклик не переривається, тому час може перевищити межу на один виклик",
                "no_guarantee": "Google не зупиняє сервер за балансом одиниць. Другий сервер без цього checkpoints.zip про витрати не знає"}
