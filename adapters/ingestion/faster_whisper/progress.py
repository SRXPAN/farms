"""Watchdog-friendly progress for long CPU transcriptions (regression B7).

faster-whisper yields segments lazily; on CPU a 12 min podcast used to print nothing between the
initial 5 % event and the end, so the core watchdog (idle_timeout_sec) killed a healthy process.
Heartbeat emits a RUNNING event at least every ``interval`` seconds of wall time (from a background
thread, so even one slow 30 s chunk keeps the adapter alive), and progress moves 10 %..95 % with the
position of the last decoded segment in the audio.
"""

from __future__ import annotations

import threading
import time
from collections.abc import Callable, Iterable
from typing import Any, Self

SendFn = Callable[[float, str], None]


class Heartbeat:
    def __init__(self, send: SendFn, interval: float = 8.0) -> None:
        self._send = send
        self.interval = max(0.0, interval)
        self.pct = 10.0
        self.label = "транскрипція…"
        self._lock = threading.Lock()
        self._last = 0.0
        self._stop = threading.Event()
        self._thread = threading.Thread(target=self._run, name="whisper-heartbeat", daemon=True)

    def __enter__(self) -> Self:
        self.push(self.pct, self.label, force=True)
        self._thread.start()
        return self

    def __exit__(self, *_exc: object) -> None:
        self._stop.set()
        self._thread.join(timeout=2)

    def push(self, pct: float, label: str, force: bool = False) -> None:
        """Record progress; emit now if forced or the interval has elapsed since the last event."""
        with self._lock:
            self.pct, self.label = pct, label
            due = force or time.monotonic() - self._last >= self.interval
            if due:
                self._last = time.monotonic()
        if due:
            self._send(pct, label)

    def _run(self) -> None:
        tick = min(self.interval, 1.0) if self.interval > 0 else 0.5
        while not self._stop.wait(tick):
            with self._lock:
                due = time.monotonic() - self._last >= self.interval
                if due:
                    self._last = time.monotonic()
                pct, label = self.pct, self.label
            if due:
                self._send(pct, label)


def fmt_clock(sec: float) -> str:
    sec = max(0, int(sec))
    return f"{sec // 60:02d}:{sec % 60:02d}"


def collect_segments(segs_iter: Iterable[Any], duration_sec: float, hb: Heartbeat) -> list[dict[str, Any]]:
    """Drain the lazy segment generator, reporting audio position as 10..95 % progress."""
    out: list[dict[str, Any]] = []
    for seg in segs_iter:
        out.append({
            "start_ms": round(seg.start * 1000),
            "end_ms": round(seg.end * 1000),
            "text": seg.text.strip(),
            "no_speech_prob": float(getattr(seg, "no_speech_prob", 0.0)),
            "words": [
                {
                    "start_ms": round(w.start * 1000),
                    "end_ms": round(w.end * 1000),
                    "word": w.word,
                    "prob": float(getattr(w, "probability", 0.0)),
                }
                for w in (getattr(seg, "words", None) or [])
            ],
        })
        frac = min(1.0, float(seg.end) / duration_sec) if duration_sec > 0 else 0.0
        hb.push(round(10 + 85 * frac, 1), f"транскрипція {fmt_clock(seg.end)} / {fmt_clock(duration_sec)}")
    hb.push(95.0, f"транскрипція {fmt_clock(duration_sec)} / {fmt_clock(duration_sec)}", force=True)
    return out
