"""Where a sentence really sounds. An engine without word times gets them from the measured speech: words start and
stop with it, and a comma falls on the pause that is heard."""

from __future__ import annotations

import re
from itertools import pairwise
from typing import Any

import numpy as np

from text_clean import spoken_tokens

STEP_MS = 10
GAP_MS = 90  # shorter silence is a consonant, not a pause
NEAR_MS = 220  # a pause this far from the end of a word belongs to it
STOPS = re.compile(r"[,;:.!?…—–-]+[\"”’»)]*$")


def runs(pcm: np.ndarray, rate: int) -> list[tuple[float, float]]:
    """Stretches of speech in milliseconds. Empty when nothing can be told apart from silence."""
    step = max(1, rate * STEP_MS // 1000)
    if len(pcm) < 4 * step:
        return []
    level = np.sqrt(np.mean(pcm[: len(pcm) // step * step].astype(np.float32).reshape(-1, step) ** 2, axis=1))
    loud = np.flatnonzero(level > max(1e-4, float(np.percentile(level, 95)) * 0.05))
    if not len(loud):
        return []
    out: list[list[int]] = []
    for k in loud:
        if out and (k - out[-1][1]) * STEP_MS < GAP_MS:
            out[-1][1] = int(k) + 1
        else:
            out.append([int(k), int(k) + 1])
    return [(a * STEP_MS, b * STEP_MS) for a, b in out if (b - a) * STEP_MS >= 40]


def _weights(tokens: list[str]) -> list[int]:
    return [sum(ch.isalnum() for ch in t) + 1 for t in tokens]


def _split(tokens: list[str], sound: list[tuple[float, float]]) -> list[tuple[int, float, float]]:
    """(index after the last word, start, end) of every part between the pauses that end a word."""
    weights = _weights(tokens)
    total = sum(b - a for a, b in sound)
    ends = [float(x) * total / sum(weights) for x in np.cumsum(weights)]
    parts, first, begin, heard = [], 0, sound[0][0], 0.0
    for (a, b), (after, _) in pairwise(sound):
        heard += b - a
        choice = range(first + 1, len(tokens))
        best = min(choice, key=lambda k: abs(ends[k - 1] - heard) - (NEAR_MS if STOPS.search(tokens[k - 1]) else 0), default=None)
        if best is None:
            break
        far = abs(ends[best - 1] - heard)
        if far <= NEAR_MS or STOPS.search(tokens[best - 1]) and far <= 3 * NEAR_MS:
            parts.append((best, begin, b))
            first, begin = best, after
    return [*parts, (len(tokens), begin, sound[-1][1])]


def words_on(sentence: str, start_ms: float, pcm: np.ndarray, rate: int) -> list[dict[str, Any]]:
    """Words of one sentence on the timeline. Empty when the sound does not help, then the letters decide."""
    tokens, sound = spoken_tokens(sentence), runs(pcm, rate)
    if not tokens or not sound or sound[-1][1] - sound[0][0] < 40 * len(tokens):
        return []
    out: list[dict[str, Any]] = []
    first = 0
    for until, a, b in _split(tokens, sound):
        mine = tokens[first:until]
        weights = _weights(mine)
        at, unit = a, (b - a) / sum(weights)
        for k, (tok, w) in enumerate(zip(mine, weights, strict=True)):
            end = b if k == len(mine) - 1 else at + unit * w * 0.96
            out.append({"start_ms": round(start_ms + at), "end_ms": round(start_ms + end), "word": re.sub(r"^\W+|\W+$", "", tok) or tok})
            at += unit * w
        first = until
    return out
