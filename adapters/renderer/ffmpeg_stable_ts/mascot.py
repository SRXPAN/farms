"""Animated mascot: a layered character that speaks, blinks and gestures on a transparent video.

A pack is a folder with mascot.json and PNG layers (scripts/build_mascots.py). A single PNG or WebP
of the owner works too: it bounces with the voice, without a moving mouth.
"""

from __future__ import annotations

import json
import math
import random
import subprocess
from collections.abc import Iterator
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
from typing import Any

import cv2
import numpy as np

import lipsync
from lipsync import FPS

W, H = 640, 760
PAD = 60  # room for hops, tilts and the outline
HOOK_SCALE = 1.35
EXCITED = ("energ", "hype", "epic", "wild", "extrem", "excit", "thrill", "intens", "dynam", "shock", "surpris", "wow")
HAPPY = ("sun", "relax", "smooth", "happy", "fun", "cool", "warm", "play", "joy", "calm", "inspir", "hope")


def hue_matrix(degrees: float) -> np.ndarray:
    """The CSS hue-rotate() matrix, so the studio preview shows the colour of the video."""
    a = math.radians(degrees)
    c, s = math.cos(a), math.sin(a)
    return np.array([
        [0.213 + c * 0.787 - s * 0.213, 0.715 - c * 0.715 - s * 0.715, 0.072 - c * 0.072 + s * 0.928],
        [0.213 - c * 0.213 + s * 0.143, 0.715 + c * 0.285 + s * 0.140, 0.072 - c * 0.072 - s * 0.283],
        [0.213 - c * 0.213 - s * 0.787, 0.715 - c * 0.715 + s * 0.715, 0.072 + c * 0.928 + s * 0.072]], dtype=np.float32)


def load_layer(path: Path, hue: float = 0) -> np.ndarray:
    """RGBA float32 0..1 with premultiplied colour."""
    raw = cv2.imdecode(np.fromfile(path, dtype=np.uint8), cv2.IMREAD_UNCHANGED)
    if raw is None or raw.ndim != 3 or raw.shape[2] != 4:
        raise ValueError(f"маскот: потрібне зображення з прозорим тлом ({path.name})")
    img = cv2.cvtColor(raw, cv2.COLOR_BGRA2RGBA).astype(np.float32) / 255
    if hue % 360:
        img[..., :3] = np.clip(img[..., :3] @ hue_matrix(hue).T, 0, 1)
    img[..., :3] *= img[..., 3:]
    return img


def over(bottom: np.ndarray, top: np.ndarray) -> np.ndarray:
    return top + bottom * (1 - top[..., 3:])


# A pack of the owner may lack the newer layers. Each falls back to the nearest simpler one.
INSTEAD = {
    "body_think": "body_point", "body_shrug": "body_cheer", "body_hold": "body_point", "body_cheer": "body_wave", "body_wave": "body_idle",
    "body_point": "body_idle", **{f"eyes_{e}": "eyes_open" for e in ("closed", "happy", "wide", "left", "right", "up", "squint", "sad", "angry")},
    "mouth_flat": "mouth_X", "mouth_sad": "mouth_X", "mouth_A": "mouth_X", "mouth_B": "mouth_C", "mouth_C": "mouth_D", "mouth_E": "mouth_D", "mouth_F": "mouth_E",
}
NEEDED = ("head", "body_idle", "eyes_open", "mouth_X", "mouth_D")


class Character:
    """Layers of one mascot. The head group turns around the neck, the body only breathes."""

    def __init__(self, source: Path, hue: float = 0) -> None:
        self.source, self.hue, self.cache = source, hue, {}
        self.layered = source.is_dir()
        self.neck = (W / 2, float(H))
        if self.layered:
            meta = json.loads((source / "mascot.json").read_text(encoding="utf-8"))
            if (meta["width"], meta["height"]) != (W, H):
                raise ValueError("маскот: несподіваний розмір шарів")
            lost = [name for name in NEEDED if not (source / f"{name}.png").is_file()]
            if lost:
                raise ValueError(f"маскот: у наборі немає шару {lost[0]}.png")
            self.neck = (float(meta["neck"][0]), float(meta["neck"][1]))

    def layer(self, name: str) -> np.ndarray:
        if name not in self.cache:
            found = name
            while not (self.source / f"{found}.png").is_file() and found in INSTEAD:
                found = INSTEAD[found]
            self.cache[name] = load_layer(self.source / f"{found}.png", self.hue)
            if self.cache[name].shape != (H, W, 4):
                raise ValueError(f"маскот: шар {found}.png має інший розмір")
        return self.cache[name]

    def prop(self, name: str) -> np.ndarray | None:
        return self.layer(f"prop_{name}") if self.layered and name and (self.source / f"prop_{name}.png").is_file() else None

    def body(self, pose: str) -> np.ndarray | None:
        return self.layer(f"body_{pose}") if self.layered else None

    def head(self, eyes: str, mouth: str) -> np.ndarray:
        key = (eyes, mouth) if self.layered else ("", "")
        if key not in self.cache:
            if self.layered:
                img = over(over(self.layer("head"), self.layer(f"eyes_{eyes}")), self.layer(f"mouth_{mouth}"))
            else:
                img = np.zeros((H, W, 4), np.float32)
                raw = load_layer(self.source, self.hue)
                k = min((W - 20) / raw.shape[1], (H - 20) / raw.shape[0])
                raw = cv2.resize(raw, None, fx=k, fy=k, interpolation=cv2.INTER_AREA)
                h, w = raw.shape[:2]
                img[H - h: H, (W - w) // 2: (W - w) // 2 + w] = raw
            self.cache[key] = img
        return self.cache[key]


def act(mood: str, index: int, count: int, text: str) -> tuple[str, str]:
    """Gesture and look of a scene: greet, explain, react, say goodbye."""
    mood = mood.lower()
    if index == 0:
        return "wave", "wide"
    if index == count - 1:
        return "wave", "happy"
    if any(m in mood for m in EXCITED):
        return "cheer", "happy" if index % 2 else "wide"
    if any(ch.isdigit() for ch in text):
        return "point", "wide"
    if any(m in mood for m in HAPPY):
        return ("point", "happy") if index % 2 else ("wave", "happy")
    return "point", "open"


def plan(frames: int, scenes: list[dict[str, Any]], seed: str) -> tuple[list[str], list[str], list[int]]:
    """Pose, eyes and the first frame of the current gesture for every frame."""
    pose, eyes, since = ["idle"] * frames, ["open"] * frames, [0] * frames
    for i, sc in enumerate(scenes):
        first = min(frames, int(sc["start_ms"]) * FPS // 1000)
        last = min(frames, int(sc["end_ms"]) * FPS // 1000)
        gesture, look = act(str(sc.get("mood") or ""), i, len(scenes), str(sc.get("text") or ""))
        # The gesture opens the scene, then the arms rest: constant waving tires the viewer.
        hold = min(last, first + max(FPS, round((last - first) * 0.6)))
        for f in range(first, last):
            pose[f], eyes[f], since[f] = (gesture, look, first) if f < hold else ("idle", "open", hold)
    rnd = random.Random(seed)
    f = rnd.randint(40, 70)
    while f < frames:
        for k in range(f, min(frames, f + 4)):
            if eyes[k] != "happy":
                eyes[k] = "closed"
        f += rnd.randint(65, 135)
    return pose, eyes, since


def _warp(img: np.ndarray, scale: float, stretch: float, angle: float, pivot: tuple[float, float],
          dx: float, dy: float, size: tuple[int, int]) -> np.ndarray:
    a = math.radians(angle)
    c, s = math.cos(a) * scale, math.sin(a) * scale
    px, py = pivot
    ox, oy = size[0] / 2 + (px - W / 2) * scale + dx, size[1] - PAD * scale - (H - py) * scale + dy
    m = np.array([[c, -s * stretch, ox - c * px + s * stretch * py], [s, c * stretch, oy - s * px - c * stretch * py]], np.float32)
    return cv2.warpAffine(img, m, size, flags=cv2.INTER_AREA if scale < 0.5 else cv2.INTER_LINEAR)


def outline_of(width: int) -> np.ndarray:
    return cv2.getStructuringElement(cv2.MORPH_ELLIPSE, (2 * max(3, width // 55) + 1,) * 2)


def sticker(shot: np.ndarray, outline: np.ndarray) -> np.ndarray:
    """Straight-alpha RGBA with a white edge that keeps the character readable over any footage."""
    edge = cv2.dilate(shot[..., 3], outline)
    alpha = shot[..., 3] + edge * (1 - shot[..., 3])
    rgb = shot[..., :3] + (edge * (1 - shot[..., 3]))[..., None]
    out = np.empty((*alpha.shape, 4), np.uint8)
    out[..., :3] = np.clip(rgb / np.maximum(alpha, 1e-3)[..., None] * 255 + 0.5, 0, 255)
    out[..., 3] = np.clip(alpha * 255 + 0.5, 0, 255)
    return out


def frames_of(who: Character, mouths: list[str], level: np.ndarray, scenes: list[dict[str, Any]], width: int,
              seed: str, hook_ms: int) -> Iterator[bytes]:
    """Straight-alpha RGBA frames of size canvas(width)."""
    size = canvas(width)
    total = len(mouths)
    pose, eyes, since = plan(total, scenes, seed)
    soft = np.convolve(level, np.ones(5) / 5, mode="same") if total >= 5 else level
    outline = outline_of(width)
    base = width / W

    def draw(f: int) -> bytes:
        t, loud = f / FPS, float(min(1.0, soft[f]))
        # Large while greeting, then it steps back to leave the footage visible.
        back = min(1.0, max(0.0, (f - hook_ms * FPS / 1000) / 12))
        scale = base * (HOOK_SCALE + (1 - HOOK_SCALE) * back * back * (3 - 2 * back))
        enter = min(1.0, f / 11)
        drop = (1 - enter) ** 2 * size[1] * 0.9 - math.sin(enter * math.pi) * 26 * scale
        hop = math.sin(min(1.0, (f - since[f]) / 9) * math.pi) * 16 * scale if since[f] else 0.0
        breath = 1 + 0.012 * math.sin(t * 2.4)
        body = who.body(pose[f])
        head = who.head(eyes[f], mouths[f])
        if body is None:
            shot = _warp(head, scale, breath + 0.05 * loud, 2.2 * math.sin(t * 1.9), who.neck, 0, drop - hop, size)
        else:
            tilt = 2.6 * math.sin(t * 1.7) + 1.6 * math.sin(t * 5.1) * loud
            shot = over(_warp(body, scale, breath, 0, (W / 2, H), 0, drop - hop, size),
                        _warp(head, scale, 1.0, tilt, who.neck, 0, drop - hop - (9 * loud + 3 * breath) * scale, size))
        return sticker(shot, outline).tobytes()

    # OpenCV and NumPy release the GIL. Small batches keep only a few dozen frames in memory.
    with ThreadPoolExecutor(max_workers=4) as pool:
        for first in range(0, total, 32):
            yield from pool.map(draw, range(first, min(total, first + 32)))


def canvas(width: int) -> tuple[int, int]:
    """Even frame size that fits the character at its largest, with the padding around."""
    k = width / W * HOOK_SCALE
    return round((W + 2 * PAD) * k / 2) * 2, round((H + 2 * PAD) * k / 2) * 2


def position(width: int, side: str, sub_pos_pct: int, sub_size: int) -> tuple[int, int]:
    """Top-left corner of the canvas: feet above two subtitle lines, inside the UI safe zones."""
    cw, ch = canvas(width)
    feet = round(1920 * (1 - sub_pos_pct / 100)) - round(sub_size * 2.5)
    y = feet - ch + round(PAD * width / W)
    # The canvas is centred on the character, so a large greeting grows to both sides of this point.
    centre = 36 + width * HOOK_SCALE / 2 if side == "left" else 1080 - 162 - width * HOOK_SCALE / 2
    return round(centre - cw / 2), max(0, y)


def source_of(spec: dict[str, Any], root: Path) -> Path:
    source = Path(str(spec["path"])).resolve(strict=True)
    if not any(source.is_relative_to((root / p).resolve()) for p in ("config/mascots", "data/assets/mascots")):
        raise ValueError("маскот поза дозволеними теками")
    return source


def encoder_of(target: Path, size: tuple[int, int], log: Any) -> subprocess.Popen:
    """FFmpeg that turns raw RGBA frames into a transparent track."""
    return subprocess.Popen(["ffmpeg", "-y", "-v", "error", "-f", "rawvideo", "-pix_fmt", "rgba", "-s", f"{size[0]}x{size[1]}", "-r", str(FPS),
                             "-i", "-", "-c:v", "ffv1", "-level", "3", "-slices", "4", "-pix_fmt", "yuva420p", str(target)],
                            stdin=subprocess.PIPE, stderr=log)


def render_track(spec: dict[str, Any], audio: str, words: list[dict[str, Any]], total_sec: float, seed: str,
                 root: Path, target: Path) -> dict[str, Any]:
    """Write the transparent mascot video and return what the montage needs to place it."""
    source = source_of(spec, root)
    width = max(216, min(486, round(1080 * float(spec.get("size_pct") or 38) / 100)))
    side = "right" if spec.get("side") == "right" else "left"
    frames = max(1, round(total_sec * FPS))
    mouths, level = lipsync.analyse(audio, words, frames)
    who = Character(source, float(spec.get("hue") or 0))
    with target.with_suffix(".log").open("wb") as log:
        enc = encoder_of(target, canvas(width), log)
        try:
            for frame in frames_of(who, mouths, level, list(spec.get("scenes") or []), width, seed, int(spec.get("hook_ms") or 0)):
                enc.stdin.write(frame)
        finally:
            enc.stdin.close()
            code = enc.wait()
    if code != 0:
        raise RuntimeError("маскот: FFmpeg не записав доріжку")
    x, y = position(width, side, int(spec.get("sub_pos_pct") or 28), int(spec.get("sub_size") or 68))
    return {"path": str(target), "x": x, "y": y, "side": side}
