"""Pace and sound of the montage that need no files: punch-in cuts and a synthesized transition."""

from __future__ import annotations

import math
import wave
from pathlib import Path
from typing import Any

import numpy as np

PUNCH = 0.16  # extra zoom of a punch-in, about one step closer to the subject
SNAP_MS = 450
BEAT_MS = 350


def punch_ins(scenes: list[dict[str, Any]], words: list[dict[str, Any]], pace_sec: Any,
              beats: list[float] | None = None) -> list[list[int]]:
    """Frames inside each scene where the framing jumps: on a beat of the music, else on a word start. A shot longer than
    pace_sec is split evenly; a shot shorter than that stays whole."""
    try:
        pace = float(pace_sec or 0) * 1000
    except (TypeError, ValueError):
        pace = 0
    out: list[list[int]] = []
    begin = 0
    starts = [int(w["start_ms"]) for w in words]
    pulse = [b * 1000 for b in beats or []]
    for sc in scenes:
        length = int(sc["duration_ms"])
        parts = math.ceil(length / pace) if pace >= 1000 else 1
        marks = []
        for k in range(1, parts):
            want = begin + length * k / parts
            at = want
            for marks_ms, reach in ((pulse, BEAT_MS), (starts, SNAP_MS)):
                near = min(marks_ms, key=lambda ms: abs(ms - want), default=None)
                if near is not None and abs(near - want) <= reach:
                    at = near
                    break
            marks.append(round((at - begin) * 30 / 1000))
        out.append(sorted({m for m in marks if 12 <= m <= length * 30 // 1000 - 12}))
        begin += length
    return out


def punch_zoom(marks: list[int]) -> str:
    """Zoom term for zoompan: closer after the first mark, back after the second, and so on."""
    terms = [f"gte(on,{a})" + (f"*lt(on,{marks[i + 1]})" if i + 1 < len(marks) else "")
             for i, a in enumerate(marks) if i % 2 == 0]
    return f"+{PUNCH}*({'+'.join(terms)})" if terms else ""


def whoosh(target: Path) -> str:
    """A soft half-second air sweep, generated here so no licence is involved."""
    rate, n = 48000, 24000
    t = np.arange(n) / n
    noise = np.random.default_rng(7).standard_normal(n)
    out, low, band = np.zeros(n), 0.0, 0.0
    cutoff = 2 * np.sin(np.pi * (300 + 3800 * np.sin(np.pi * t) ** 2) / rate)
    for i in range(n):  # state-variable filter with a moving centre
        low += cutoff[i] * band
        band += cutoff[i] * (noise[i] - low - 0.7 * band)
        out[i] = band
    out *= np.sin(np.pi * t) ** 2
    out *= 0.7 / np.abs(out).max()
    with wave.open(str(target), "wb") as w:
        w.setnchannels(1)
        w.setsampwidth(2)
        w.setframerate(rate)
        w.writeframes((out * 32767).astype("<i2").tobytes())
    return str(target)
