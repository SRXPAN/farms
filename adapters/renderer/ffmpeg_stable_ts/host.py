"""The host scene by scene: a pose, a look, a gesture and a place for each of them.

Every scene is one transparent track. Its cache key holds everything that changes the picture, so a new pose of
one scene draws one track again and nothing else.
"""

from __future__ import annotations

import hashlib
import json
import math
import random
from collections.abc import Iterator
from concurrent.futures import ThreadPoolExecutor
from dataclasses import asdict, dataclass, field
from pathlib import Path

import numpy as np

import mascot
from layout import Spot, canvas
from lipsync import FPS
from mascot import H, W, _warp, over

REST = {"smile": "X", "flat": "flat", "sad": "sad"}
KEEP = ("sad", "angry", "squint")  # looks that carry the whole scene, the others open after the gesture
VERSION = 2


@dataclass
class Act:
    """What one character does between two frames of the video."""

    first: int
    last: int
    spot: Spot
    show: str = "corner"
    pose: str = "idle"
    eyes: str = "open"
    rest: str = "smile"
    prop: str = ""
    camera: str = ""
    hold: int = 0
    greet: int = 0  # frames of the large greeting at the start of the video
    enter: bool = False
    turns: list[tuple[str, int, int]] = field(default_factory=list)  # who speaks from frame to frame


@dataclass
class Voice:
    mouths: list[str]
    level: np.ndarray
    blink: list[bool]


def voice_of(mouths: list[str], level: np.ndarray, seed: str) -> Voice:
    total, rnd = len(mouths), random.Random(seed)
    blink = [False] * total
    f = rnd.randint(40, 70)
    while f < total:
        blink[f:f + 4] = [True] * len(blink[f:f + 4])
        f += rnd.randint(65, 135)
    soft = np.convolve(level, np.ones(5) / 5, mode="same") if total >= 5 else level
    return Voice(mouths, np.minimum(soft, 1.0), blink)


def speaks(a: Act, f: int) -> bool:
    """In a talk only the character whose turn it is moves the mouth."""
    return not a.turns or any(who == a.spot.who and first <= f < last for who, first, last in a.turns)


def face(a: Act, voice: Voice, f: int) -> tuple[str, str, str]:
    """Pose, eyes and mouth of one frame."""
    k, mine = f - a.first, speaks(a, f)
    held = k < a.hold
    pose = "hold" if a.prop else a.pose if held else "idle"
    eyes = a.eyes if held or a.eyes in KEEP else "open"
    if a.show == "scheme" and k < 1.2 * FPS:
        eyes = "right"  # look at the graphic first, then at the viewer
    if not mine:
        pose, eyes = "idle", "right"  # the listener looks at the speaker; the guest is mirrored
    if voice.blink[f] and eyes != "happy":
        eyes = "closed"
    shape = voice.mouths[f] if mine else "X"
    return pose, eyes, REST.get(a.rest, "X") if shape == "X" else shape


def _zoom(a: Act, f: int) -> float:
    if a.greet:  # large while greeting, then it steps back to leave the footage visible
        back = min(1.0, max(0.0, (f - a.greet) / 12))
        return a.spot.grow + (1 - a.spot.grow) * back * back * (3 - 2 * back)
    if a.show not in ("host", "reaction") or a.camera not in ("zoom_in", "zoom_out"):
        return 1.0
    t = (f - a.first) / max(1, a.last - a.first - 1)
    t = t * t * (3 - 2 * t)
    return 1 + 0.06 * (t if a.camera == "zoom_in" else 1 - t)


def picture(who: mascot.Character, a: Act, voice: Voice, f: int, outline: np.ndarray, settled: bool = False) -> np.ndarray:
    """One straight-alpha RGBA frame of size canvas(spot). settled skips the entrance, for a preview."""
    size, t, k = canvas(a.spot), f / FPS, f - a.first
    pose, eyes, mouth = face(a, voice, f)
    mine = speaks(a, f)
    loud = float(voice.level[f]) if mine else 0.0
    scale = a.spot.scale * _zoom(a, f)
    hop = 0.0
    if a.enter and not settled:  # pops up from the floor: nothing is ever cut by the edge of the track
        enter = min(1.0, (k + 1) / 9)
        scale *= 1 - (1 - enter) ** 3 * 0.75
        hop = math.sin(enter * math.pi) * 14 * scale
    elif not settled and a.pose != "idle":
        hop = math.sin(min(1.0, k / 9) * math.pi) * 16 * scale
    if not mine:
        hop -= max(0.0, math.sin(t * 2.1)) ** 8 * 9 * scale  # a rare small nod instead of a fake mouth
    breath = 1 + 0.012 * math.sin(t * 2.4)
    body, head = who.body(pose), who.head(eyes, mouth)
    if body is None:
        shot = _warp(head, scale, breath + 0.05 * loud, 2.2 * math.sin(t * 1.9), who.neck, 0, -hop, size)
    else:
        tilt = 2.6 * math.sin(t * 1.7) + 1.6 * math.sin(t * 5.1) * loud
        shot = over(_warp(body, scale, breath, 0, (W / 2, H), 0, -hop, size),
                    _warp(head, scale, 1.0, tilt, who.neck, 0, -hop - (9 * loud + 3 * breath) * scale, size))
        thing = who.prop(a.prop) if a.prop and mine else None
        if thing is not None:
            shot = over(shot, _warp(thing, scale, breath, 0, (W / 2, H), 0, -hop, size))
        if a.spot.flip:
            shot = shot[:, ::-1]
    return mascot.sticker(np.ascontiguousarray(shot), outline)


def frames(who: mascot.Character, a: Act, voice: Voice) -> Iterator[bytes]:
    outline = mascot.outline_of(a.spot.width)
    # OpenCV and NumPy release the GIL. Small batches keep only a few dozen frames in memory.
    with ThreadPoolExecutor(max_workers=4) as pool:
        for first in range(a.first, a.last, 24):
            yield from pool.map(lambda f: picture(who, a, voice, f, outline).tobytes(), range(first, min(a.last, first + 24)))


def digest(source: Path, hue: float) -> str:
    """The exact character: a changed layer changes every track."""
    h = hashlib.sha256(f"{hue}".encode())
    for path in sorted(source.glob("*.png")) if source.is_dir() else [source]:
        h.update(path.name.encode() + path.read_bytes())
    return h.hexdigest()


def key_of(character: str, a: Act, voice: Voice) -> str:
    part = slice(a.first, a.last)
    h = hashlib.sha256(json.dumps([VERSION, character, asdict(a), voice.mouths[part], voice.blink[part]]).encode())
    h.update(np.round(voice.level[part] * 200).astype(np.int16).tobytes())
    return h.hexdigest()[:32]


def track(who: mascot.Character, character: str, a: Act, voice: Voice, folder: Path) -> tuple[Path, bool]:
    """The track of one act and whether it was already drawn by an earlier render."""
    target = folder / f"host_{key_of(character, a, voice)}.mkv"
    if target.is_file() and target.stat().st_size > 0:
        return target, True
    draft = target.with_suffix(".part.mkv")
    with draft.with_suffix(".log").open("w+b") as log:
        enc = mascot.encoder_of(draft, canvas(a.spot), log)
        try:
            for frame in frames(who, a, voice):
                enc.stdin.write(frame)
        finally:
            enc.stdin.close()
            code = enc.wait()
    draft.with_suffix(".log").unlink(missing_ok=True)
    if code != 0:
        draft.unlink(missing_ok=True)
        raise RuntimeError("маскот: FFmpeg не записав доріжку")
    draft.replace(target)
    return target, False
