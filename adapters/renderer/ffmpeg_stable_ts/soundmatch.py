"""Finds every spoken line of the narration again inside the sound of the finished video."""

from __future__ import annotations

import subprocess
from pathlib import Path
from typing import Any

import numpy as np

RATE = 8000
REACH = RATE // 4  # the sound of the file may be late by the delay of the codec, never by more
PIECE = RATE // 2
HEARD = 0.35  # music under a voice leaves far more than this, another recording far less
CLEAR = 0.75  # below it something else is as loud as the voice; a normal bed of music leaves 0.95 and more


def sound(path: str, root: Path) -> np.ndarray:
    """Mono speech band, empty when there is nothing to read."""
    if not path or not Path(path).is_file():
        return np.zeros(0, np.float32)
    proc = subprocess.run(["ffmpeg", "-v", "error", "-i", path, "-map", "0:a:0", "-af", "highpass=f=200,lowpass=f=3400", "-ac", "1", "-ar", str(RATE), "-f", "f32le", "-"],
                          cwd=str(root), capture_output=True, check=False)
    return np.frombuffer(proc.stdout, np.float32) if proc.returncode == 0 else np.zeros(0, np.float32)


def lag_of(want: np.ndarray, whole: np.ndarray, start: int) -> tuple[int, float]:
    """The shift of a line in the whole track and how alike the two are there."""
    a = max(0, start - REACH)
    area = whole[a:start + len(want) + REACH]
    if len(area) < len(want) or not len(want):
        area = np.pad(area, (0, max(0, len(want) - len(area) + 1)))
    size = 1 << int(np.ceil(np.log2(len(area) + len(want))))
    corr = np.fft.irfft(np.fft.rfft(area, size) * np.conj(np.fft.rfft(want, size)), size)[:len(area) - len(want) + 1]
    energy = np.concatenate([[0.0], np.cumsum(area.astype(np.float64) ** 2)])
    power = np.sqrt(np.maximum(energy[len(want):] - energy[:-len(want)], 1e-9)[:len(corr)] * max(1e-9, float((want.astype(np.float64) ** 2).sum())))
    alike = np.abs(corr) / power
    k = int(np.argmax(alike))
    return a + k - start, float(alike[k])


def alike(a: np.ndarray, b: np.ndarray) -> float:
    n = min(len(a), len(b))
    return abs(float(a[:n] @ b[:n])) / max(1e-9, float(np.linalg.norm(a[:n]) * np.linalg.norm(b[:n])))


def lines_of(voice: np.ndarray, whole: np.ndarray, lines: list[dict[str, Any]]) -> list[dict[str, Any]]:
    """ok, bad (missing, cut or moved), noisy (another sound is as loud for a second) or unknown for every line, with the
    moment of the first loss."""
    out = []
    for i, line in enumerate(lines):
        entry = {"line": i + 1, "scene": int(line["scene"]), "at_ms": int(line["start_ms"]), "state": "unknown", "value": 0.0}
        out.append(entry)
        a, b = int(line["start_ms"]) * RATE // 1000, int(line["end_ms"]) * RATE // 1000
        want = voice[a:b]
        if len(want) < PIECE or float(np.abs(want).max()) < 1e-3:
            continue
        if not len(whole):
            entry["state"] = "bad"
            continue
        shift, value = lag_of(want, whole, a)
        loud, lost = float(np.sqrt((want ** 2).mean())), []
        masked, before = [], False
        for k in range(0, len(want) - PIECE + 1, PIECE):
            piece = want[k:k + PIECE]
            if float(np.sqrt((piece ** 2).mean())) < loud * 0.5:
                continue  # a pause inside the line
            there = whole[max(0, a + shift + k):a + shift + k + PIECE]
            seen = alike(piece, there) if len(there) >= PIECE // 2 else 0.0
            if seen < HEARD:
                lost.append(k)
            if seen < CLEAR and before:  # one piece may hold a short effect
                masked.append(k - PIECE)
            before = seen < CLEAR
        entry["value"] = round(value, 3)
        entry["state"] = "bad" if value < HEARD or lost else "ok"
        if entry["state"] == "ok" and masked:
            entry["state"], lost = "noisy", masked
        if lost:
            entry["at_ms"] += lost[0] * 1000 // RATE
    return out
