"""Beat times of the background music: onset strength, tempo, then dynamic programming (Ellis, 2007)."""

from __future__ import annotations

from dataclasses import dataclass
from itertools import pairwise
from typing import Any

import numpy as np

from lipsync import RATE, decode

HOP = 160  # 10 ms
WINDOW = 1024
MIN_CLARITY = 0.35  # below it the track has no steady pulse and the montage follows the words
MIN_ATTACK = 2.5  # sustained pads and drones barely change; their ripple is not a beat
SEARCH_SEC = 4.0  # how much of the intro may be skipped so that the cuts land on beats
NUDGE_MS = 180  # a cut may lead or trail the sentence by this much without looking late
MIN_SCENE_MS = 700
NEAR_SEC = 0.07  # a cut this close to a beat feels in time


@dataclass
class Pulse:
    beats: np.ndarray  # seconds
    bpm: float


def onsets(pcm: np.ndarray) -> np.ndarray:
    count = 1 + (len(pcm) - WINDOW) // HOP
    if count < 400:
        return np.zeros(0)
    pcm = pcm / max(1e-3, float(np.percentile(np.abs(pcm), 99.5)))  # a quiet master is judged the same way
    window = np.hanning(WINDOW).astype(np.float32)
    # Blocks keep a three-minute track within a few megabytes.
    spectra = [np.log1p(100 * np.abs(np.fft.rfft(np.lib.stride_tricks.sliding_window_view(
        pcm[a * HOP: (min(a + 1000, count) - 1) * HOP + WINDOW], WINDOW)[::HOP] * window, axis=1)))
        @ _bands() for a in range(0, count, 1000)]
    flux = np.maximum(0, np.diff(np.concatenate(spectra), axis=0, prepend=np.zeros((1, 40)))).sum(axis=1)
    flux[0] = 0
    flux -= np.convolve(flux, np.ones(100) / 100, "same")
    flux = np.maximum(0, flux)
    return flux / flux.std() if flux.std() > MIN_ATTACK else np.zeros(0)


def _bands() -> np.ndarray:
    """40 equal averages on a logarithmic frequency axis."""
    edges = np.geomspace(2, WINDOW // 2 + 1, 41)
    bins = np.arange(WINDOW // 2 + 1)
    out = np.zeros((len(bins), 40), dtype=np.float32)
    for k in range(40):
        inside = (bins >= int(edges[k])) & (bins < max(int(edges[k]) + 1, int(edges[k + 1])))
        out[inside, k] = 1 / inside.sum()
    return out


def track(pcm: np.ndarray) -> Pulse | None:
    """Beats of a signal, or None when it has no clear pulse."""
    env = onsets(pcm)
    if not len(env):
        return None
    env = np.convolve(env, np.hanning(7) / np.hanning(7).sum(), "same")
    flat = env - env.mean()
    size = 2 ** int(np.ceil(np.log2(2 * len(flat))))
    corr = np.fft.irfft(np.abs(np.fft.rfft(flat, size)) ** 2)[: len(flat)]
    corr /= corr[0] + 1e-9
    lags = np.arange(33, 101)  # 60..180 BPM
    lag = int(lags[np.argmax(corr[lags] * np.exp(-0.5 * np.log2(lags / 50) ** 2))])
    if corr[lag] < MIN_CLARITY:
        return None
    score, back = env.copy(), np.full(len(env), -1)
    steps = np.arange(-2 * lag, -(lag // 2) + 1)
    cost = 100 * np.log(-steps / lag) ** 2
    for i in range(2 * lag, len(env)):
        options = score[i + steps] - cost
        k = int(np.argmax(options))
        score[i] += options[k]
        back[i] = i + steps[k]
    at = len(env) - lag + int(np.argmax(score[-lag:]))
    found = []
    while at >= 0:
        found.append(at)
        at = back[at]
    # An onset shows once it reaches the middle of the analysis window.
    beats = (np.array(found[::-1]) * HOP + WINDOW / 2) / RATE
    return Pulse(beats, 60 * (len(beats) - 1) / float(beats[-1] - beats[0])) if len(beats) > 4 else None


def align(pulse: Pulse, cuts: list[float]) -> float:
    """Seconds of the track to skip so that most scene cuts fall on a beat. The voice never moves."""
    if not cuts:
        return 0.0
    shifts = np.arange(0, SEARCH_SEC, 0.01)
    marks = np.asarray(cuts)[None, :] + shifts[:, None]
    after = np.clip(np.searchsorted(pulse.beats, marks), 1, len(pulse.beats) - 1)
    gap = np.minimum(np.abs(marks - pulse.beats[after - 1]), np.abs(pulse.beats[after] - marks))
    return round(float(shifts[np.argmax(np.exp(-0.5 * (gap / (NEAR_SEC / 2)) ** 2).sum(axis=1))]), 2)


def nudge(scenes: list[dict[str, Any]], pulse: list[float]) -> list[dict[str, Any]]:
    """Scenes with their cuts moved onto the nearest beat. A shot is never stretched past its own length."""
    out = [dict(s) for s in scenes]
    begin = 0
    for a, b in pairwise(out):
        cut = begin + int(a["duration_ms"])
        beat = round(min(pulse, key=lambda t: abs(t * 1000 - cut), default=1e9) * 1000)
        move = beat - cut
        grows, shrinks = (a, b) if move > 0 else (b, a)
        size = abs(move)
        if (size <= NUDGE_MS and int(shrinks["duration_ms"]) - size >= MIN_SCENE_MS
                and int(grows["duration_ms"]) + size <= int(grows.get("source_ms") or 0)):
            a["duration_ms"], b["duration_ms"] = int(a["duration_ms"]) + move, int(b["duration_ms"]) - move
        begin += int(a["duration_ms"])
    begin = 0
    for s in out:
        end = begin + int(s["duration_ms"])
        s["frames"] = (end * 30 + 500) // 1000 - (begin * 30 + 500) // 1000  # the same rounding as the core
        begin = end
    return out


def cut_times(scenes: list[dict[str, Any]]) -> list[float]:
    return [sum(int(s["duration_ms"]) for s in scenes[:j]) / 1000 for j in range(1, len(scenes))]


def follow(music: str, seconds: float, cuts: list[float]) -> dict[str, Any]:
    """Beats on the timeline of the video, with the intro to skip. Empty when there is nothing to follow."""
    need = seconds + SEARCH_SEC + 1
    pcm = decode(music, need)
    if len(pcm) < RATE:
        return {}
    if len(pcm) < need * RATE:  # the mixer loops a short track the same way
        pcm = np.tile(pcm, int(np.ceil(need * RATE / len(pcm))))[: int(need * RATE)]
    pulse = track(pcm)
    if pulse is None:
        return {}
    skip = align(pulse, cuts)
    beats = [round(float(b - skip), 3) for b in pulse.beats if 0 <= b - skip <= seconds]
    return {"beats": beats, "skip": skip, "bpm": round(pulse.bpm, 1)}


def on_beat(cuts: list[float], beats: list[float]) -> int:
    return sum(1 for c in cuts if any(abs(c - b) <= NEAR_SEC for b in beats))
