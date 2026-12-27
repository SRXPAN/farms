"""Pace of the montage: punch-in cuts, the places of transitions and the level of the music along the story."""

from __future__ import annotations

import math
from typing import Any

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
        step = pace * max(0.6, min(1.6, float(beat_of(sc).get("hold") or 1)))
        parts = math.ceil(length / step) if pace >= 1000 else 1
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


def beat_of(scene: dict[str, Any]) -> dict[str, Any]:
    """How the core wants the scene cut. Empty for a story without a plan of delivery."""
    beat = scene.get("beat")
    return beat if isinstance(beat, dict) else {}


def accents(scenes: list[dict[str, Any]]) -> list[float] | None:
    """Seconds where the story turns: the only cuts with a transition. None when nothing is planned."""
    if not any(map(beat_of, scenes)):
        return None
    out, at = [], 0
    for s in scenes:
        if at and beat_of(s).get("accent"):
            out.append(at / 1000)
        at += int(s["duration_ms"])
    return out


def bed(scenes: list[dict[str, Any]]) -> list[tuple[float, float]]:
    """Music level of the plot as (second, share of the brand level) at every change."""
    if not any(map(beat_of, scenes)):
        return []
    out: list[tuple[float, float]] = []
    at = 0
    for s in scenes:
        level = max(0.3, min(1.4, float(beat_of(s).get("music") or 1)))
        if not out or out[-1][1] != level:
            out.append((at / 1000, level))
        at += int(s["duration_ms"])
    return out
