"""One spoken line as a file: voiced once, trimmed, and kept until its text, speaker or settings change."""

from __future__ import annotations

import hashlib
import json
import os
import re
import wave
from dataclasses import dataclass
from pathlib import Path
from typing import Any

import numpy as np

import vad_trim

KEY = re.compile(r"[a-f0-9]{32,64}")
KEEP = 60  # files of older texts that may still come back
LEAD_MS, TAIL_MS = 30, 60  # silence left at the edges, enough for a breath and a soft consonant
QUIET = 0.006


@dataclass
class Unit:
    pcm: np.ndarray
    rate: int
    words: list[dict[str, Any]]
    cuts: list[list[int]]
    missing: list[str]
    engine: str
    voice: str
    reused: bool = False

    @property
    def ms(self) -> float:
        return len(self.pcm) * 1000 / self.rate


def edges(pcm: np.ndarray, rate: int, first_ms: float, last_ms: float) -> tuple[int, int]:
    """Samples that hold the line. Sound next to the words stays, so no consonant or breath is cut."""
    step = max(1, rate // 100)
    level = np.sqrt(np.mean(pcm[: len(pcm) // step * step].reshape(-1, step) ** 2, axis=1)) if len(pcm) >= step else np.zeros(1)
    loud = np.flatnonzero(level > QUIET)
    if not len(loud):
        raise RuntimeError("порожня репліка")
    begin = min(loud[0] * step, round(first_ms * rate / 1000)) if first_ms > 0 else loud[0] * step
    end = max((loud[-1] + 1) * step, round(last_ms * rate / 1000))
    return max(0, begin - rate * LEAD_MS // 1000), min(len(pcm), end + rate * TAIL_MS // 1000)


def crop(unit: Unit) -> Unit:
    a, b = edges(unit.pcm, unit.rate, unit.words[0]["start_ms"], unit.words[-1]["end_ms"])
    shift, size = a * 1000 / unit.rate, (b - a) * 1000 / unit.rate
    last = 0
    for w in unit.words:
        w["start_ms"] = max(last, round(w["start_ms"] - shift))
        w["end_ms"] = max(w["start_ms"] + 1, min(int(size), round(w["end_ms"] - shift)))
        last = w["end_ms"]
    unit.cuts = [[round(at - shift), cut] for at, cut in unit.cuts if 0 <= at - shift <= size]
    unit.pcm = unit.pcm[a:b]
    return unit


def load(folder: Path, key: str) -> Unit | None:
    """A damaged or half-written file is never used."""
    try:
        meta = json.loads((folder / f"{key}.json").read_text(encoding="utf-8"))
        audio = folder / f"{key}.wav"
        if hashlib.sha256(audio.read_bytes()).hexdigest() != meta["sha256"]:
            return None
        pcm, rate = vad_trim._decode_audio(audio)
        return Unit(pcm, rate, meta["words"], meta["cuts"], meta["missing"], meta["engine"], meta["voice"], True)
    except (OSError, ValueError, KeyError, RuntimeError, TypeError, EOFError, wave.Error):
        return None


def save(folder: Path, key: str, unit: Unit) -> None:
    folder.mkdir(parents=True, exist_ok=True)
    audio = folder / f"{key}.wav"
    vad_trim._write_atomic(audio, unit.pcm, unit.rate)
    meta = {"sha256": hashlib.sha256(audio.read_bytes()).hexdigest(), "words": unit.words, "cuts": unit.cuts,
            "missing": unit.missing, "engine": unit.engine, "voice": unit.voice}
    part = folder / f"{key}.json.part"
    with part.open("w", encoding="utf-8") as fh:
        json.dump(meta, fh, ensure_ascii=False)
        fh.flush()
        os.fsync(fh.fileno())
    os.replace(part, folder / f"{key}.json")


def prune(folder: Path, used: set[str]) -> None:
    old = sorted((p for p in folder.glob("*.wav") if p.stem not in used), key=lambda p: p.stat().st_mtime, reverse=True)
    for p in old[KEEP:]:
        p.unlink(missing_ok=True)
        p.with_suffix(".json").unlink(missing_ok=True)


def level(pcm: np.ndarray) -> float:
    """Loudness of the speech itself, without the pauses in it."""
    loud = np.abs(pcm) > QUIET * 2
    return float(np.sqrt(np.mean(pcm[loud] ** 2))) if loud.any() else 0.0


def join(units: list[Unit], pauses: list[int]) -> tuple[np.ndarray, list[float]]:
    """One track: lines at one loudness, soft joints and the planned silence. Returns the start of every line, ms."""
    rate = units[0].rate
    if any(u.rate != rate for u in units):
        raise RuntimeError("репліки мають різну частоту")
    heard = [level(u.pcm) for u in units]
    target = float(np.median([h for h in heard if h > 0] or [0.1]))
    pieces: list[np.ndarray] = []
    starts: list[float] = []
    at = 0
    for i, (u, pause) in enumerate(zip(units, pauses, strict=True)):
        pcm = u.pcm * min(1.8, max(0.55, target / heard[i])) if heard[i] else u.pcm.copy()
        fade = rate * vad_trim.FADE_MS // 1000
        vad_trim._apply_fade(pcm, fade, at_start=True)
        vad_trim._apply_fade(pcm, fade, at_start=False)
        rest = max(0, rate * (pause - (0 if i == len(units) - 1 else LEAD_MS) - TAIL_MS) // 1000)
        pieces += [pcm.astype(np.float32), np.zeros(rest, np.float32)]
        starts.append(at * 1000 / rate)
        at += len(pcm) + rest
    out = np.concatenate(pieces)
    top = float(np.abs(out).max())
    return (out / top * 0.97 if top > 0.97 else out), starts


def stretch(pcm: np.ndarray, rate: int, words: list[dict[str, Any]], joints: list[tuple[int, int]], tail: int) -> np.ndarray:
    """A whole narration keeps its own reading. Only a pause between two scenes grows to the planned one, and the
    end gets its silence. joints are (index of the first word of a scene, wanted pause before it)."""
    pieces, cut, shift = [], 0, 0
    want = dict(joints)
    for i, w in enumerate(words):
        if i in want and i > 0:
            gap = w["start_ms"] + shift - words[i - 1]["end_ms"]
            if gap < want[i]:
                middle = round((w["start_ms"] + (words[i - 1]["end_ms"] - shift)) / 2 * rate / 1000)
                middle = max(cut, min(len(pcm), middle))
                pieces += [pcm[cut:middle], np.zeros(round((want[i] - gap) * rate / 1000), np.float32)]
                cut, shift = middle, shift + want[i] - gap
        w["start_ms"] += shift
        w["end_ms"] += shift
    pieces.append(pcm[cut:])
    out = np.concatenate(pieces)
    short = tail - (len(out) * 1000 / rate - words[-1]["end_ms"])
    return np.concatenate([out, np.zeros(round(short * rate / 1000), np.float32)]) if short > 0 else out
