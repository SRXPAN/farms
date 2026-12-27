"""The drawn background and the card of a scene without footage, written as a silent clip."""

from __future__ import annotations

import hashlib
import json
import math
import subprocess
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
from typing import Any

import cv2
import numpy as np

import cards
from layout import Box
from lipsync import FPS
from pen import TINTS, tint

W, H = 1080, 1920
SMALL = (135, 240)
ENTER = 27  # frames of the entrance of a card
VERSION = 2
MOODS = {"curious": "violet", "shock": "amber", "humor": "amber", "thinking": "blue", "serious": "blue", "anger": "red", "suspicion": "violet",
         "delight": "green", "sadness": "blue"}
_X, _Y = np.meshgrid(np.linspace(0, 1, SMALL[0], dtype=np.float32), np.linspace(0, H / W, SMALL[1], dtype=np.float32))
_GRAIN = np.random.default_rng(11).integers(-2, 3, (H, W, 1), dtype=np.int16)  # hides the steps of a dark gradient


def colour_of(graphic: dict[str, Any] | None, emotion: str) -> tuple[int, int, int]:
    name = tint(graphic.get("tint")) if graphic else TINTS[MOODS.get(emotion, "teal")]
    return tuple(int(name[i:i + 2], 16) for i in (1, 3, 5))


def background(colour: tuple[int, int, int], f: int) -> np.ndarray:
    """RGB frame: a dark room with two slow lights. It never stands still, so the video is never frozen."""
    t = f / FPS
    glow = np.zeros_like(_X)
    for x, y, r, power in ((0.5 + 0.32 * math.sin(t * 0.7), 0.55 + 0.2 * math.cos(t * 0.5), 0.62, 0.34),
                           (0.5 - 0.36 * math.cos(t * 0.6), 1.25 + 0.2 * math.sin(t * 0.8), 0.5, 0.22)):
        glow += power * np.exp(-((_X - x) ** 2 + (_Y - y) ** 2) / (r * r / 2))
    base = 17 + 9 * _Y[..., None]
    small = base + glow[..., None] * np.array(colour, np.float32)
    big = cv2.resize(small, (W, H), interpolation=cv2.INTER_LINEAR).astype(np.int16)
    return np.clip(big + _GRAIN, 0, 255).astype(np.uint8)


def put(frame: np.ndarray, layer: np.ndarray, x: int, y: int, strength: float = 1.0) -> None:
    """Blend a straight-alpha RGBA layer into an RGB frame in place. Parts outside the frame are dropped."""
    x0, y0, x1, y1 = max(0, x), max(0, y), min(frame.shape[1], x + layer.shape[1]), min(frame.shape[0], y + layer.shape[0])
    if x1 <= x0 or y1 <= y0:
        return
    top = layer[y0 - y:y1 - y, x0 - x:x1 - x]
    a = top[..., 3:].astype(np.float32) / 255 * strength
    under = frame[y0:y1, x0:x1]
    under[:] = (top[..., :3] * a + under * (1 - a) + 0.5).astype(np.uint8)


def floor_of(floor: list[tuple[int, int, int]]) -> tuple[np.ndarray, int] | None:
    """Soft light under the feet of every character (centre, feet, width) and its first row in the frame."""
    if not floor:
        return None
    small = np.zeros((H // 4, W // 4), np.float32)
    for x, y, width in floor:
        cv2.ellipse(small, (round(x / 4), round(y / 4) - 4), (round(width * 0.62 / 4), round(width * 0.11 / 4)), 0, 0, 360, 1.0, -1)
    light = cv2.resize(cv2.GaussianBlur(small, (0, 0), 7), (W, H), interpolation=cv2.INTER_LINEAR)
    rows = np.flatnonzero(light.max(axis=1) > 0.02)
    first, last = int(rows[0]), int(rows[-1]) + 1
    out = np.full((last - first, W, 4), 255, np.uint8)
    out[..., 3] = (light[first:last] * 46).astype(np.uint8)
    return out, first


def frame(box: Box | None, colour: tuple[int, int, int], f: int, card: np.ndarray | None, floor: tuple[np.ndarray, int] | None) -> np.ndarray:
    out = background(colour, f)
    if floor is not None:
        put(out, floor[0], 0, floor[1])
    if card is not None and box is not None:
        p = min(1.0, f / 8)
        put(out, card, box[0], box[1] + round(36 * (1 - cards.ease(p))), p)
    return out


def clip(graphic: dict[str, Any] | None, box: Box | None, emotion: str, count: int, fonts: Path, folder: Path,
         floor: list[tuple[int, int, int]]) -> tuple[Path, bool]:
    """The clip of one drawn scene and whether it was already drawn by an earlier render."""
    key = hashlib.sha256(json.dumps([VERSION, graphic, box, MOODS.get(emotion), count, floor], sort_keys=True).encode()).hexdigest()[:32]
    target = folder / f"scene_{key}.mp4"
    if target.is_file() and target.stat().st_size > 0:
        return target, True
    colour = colour_of(graphic, emotion)
    light, steps = floor_of(floor), []
    if graphic and box:
        with ThreadPoolExecutor(max_workers=4) as pool:
            steps = list(pool.map(lambda k: np.asarray(cards.draw(graphic, box[2], box[3], k / (ENTER - 1), fonts)), range(min(ENTER, count))))
    draft = target.with_suffix(".part.mp4")
    enc = subprocess.Popen(["ffmpeg", "-y", "-v", "error", "-f", "rawvideo", "-pix_fmt", "rgb24", "-s", f"{W}x{H}", "-r", str(FPS), "-i", "-",
                            "-c:v", "libx264", "-preset", "veryfast", "-crf", "14", "-pix_fmt", "yuv420p", str(draft)],
                           stdin=subprocess.PIPE, stderr=subprocess.DEVNULL)
    try:
        with ThreadPoolExecutor(max_workers=4) as pool:
            for first in range(0, count, 16):
                for out in pool.map(lambda f: frame(box, colour, f, steps[min(f, len(steps) - 1)] if steps else None, light),
                                    range(first, min(count, first + 16))):
                    enc.stdin.write(out.tobytes())
    finally:
        enc.stdin.close()
        code = enc.wait()
    if code != 0:
        draft.unlink(missing_ok=True)
        raise RuntimeError("FFmpeg не записав мальовану сцену")
    draft.replace(target)
    return target, False
