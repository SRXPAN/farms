"""Finds the frame of a finished video again inside the shot it was cut from: the same place, no foreign picture on it."""

from __future__ import annotations

from typing import Any

import cv2
import numpy as np

W, H, FPS_OUT = 1080, 1920, 30
# Where multi_scene.build_command puts the planned stickers. The overlay may stand on either side.
STICKERS = {"meme": [(550, 520, 360, 240)], "overlay": [(120, 1080, 280, 280), (680, 1080, 280, 280)]}
COARSE, FINE = 8, 4
SAME = 0.62  # the shot is there
OTHER = 0.42  # it is not; between the two nobody can say
FLAT = 5.0  # a picture without detail cannot be compared
CELL = 15  # one block of the quarter-size frame
STRANGE = 14.0  # brightness
ALIEN = 6  # blocks that hold together: 1 % of the picture, a small webcam is three times as large


NEAR = 4  # frames: rates differ and a beat may move a cut a little


def frame_of(path: str, index: int) -> list[np.ndarray]:
    """The planned source frame and its neighbours, repeated from the start when the shot is shorter."""
    cap = cv2.VideoCapture(path)
    try:
        fps, count = cap.get(cv2.CAP_PROP_FPS) or 30.0, int(cap.get(cv2.CAP_PROP_FRAME_COUNT) or 0)
        if count < 1:
            return []
        first = max(0, round(index * fps / FPS_OUT) % count - NEAR)
        cap.set(cv2.CAP_PROP_POS_FRAMES, first)
        out = []
        for _ in range(2 * NEAR + 1):
            ok, img = cap.read()
            if ok and img is not None:
                out.append(cv2.cvtColor(img, cv2.COLOR_BGR2GRAY))
        return out
    finally:
        cap.release()


def shrink(img: np.ndarray, by: int) -> np.ndarray:
    return cv2.resize(img, (W // by, H // by), interpolation=cv2.INTER_AREA)


def _search(real: np.ndarray, mask: np.ndarray, source: np.ndarray, by: int, zooms: list[float]) -> tuple[float, float, np.ndarray | None]:
    """The best place of the frame inside the shot: likeness, zoom and the part of the shot that belongs there."""
    sh, sw = source.shape[:2]
    base = max(H / sh, W / sw) / by
    best: tuple[float, float, np.ndarray | None] = (-1.0, 1.0, None)
    for z in zooms:
        k = base * z
        big = cv2.resize(source, (max(real.shape[1], round(sw * k)), max(real.shape[0], round(sh * k))), interpolation=cv2.INTER_AREA if k < 1 else cv2.INTER_LINEAR)
        score = cv2.matchTemplate(big, real, cv2.TM_CCOEFF_NORMED, mask=mask)
        score[~np.isfinite(score)] = -1
        _, top, _, (x, y) = cv2.minMaxLoc(score)
        if top > best[0]:
            best = float(top), z, big[y:y + real.shape[0], x:x + real.shape[1]]
    return best


def _filled(source: np.ndarray, by: int) -> tuple[np.ndarray, np.ndarray]:
    """A wide shot shown whole in the middle: the picture and where it lies."""
    sh, sw = source.shape[:2]
    high = min(H, round(sh * W / sw)) // by
    out, where = np.zeros((H // by, W // by), np.uint8), np.zeros((H // by, W // by), np.uint8)
    y = (H // by - high) // 2
    out[y:y + high] = cv2.resize(source, (W // by, high), interpolation=cv2.INTER_AREA)
    where[y:y + high] = 255
    return out, where


def likeness(a: np.ndarray, b: np.ndarray, mask: np.ndarray) -> float:
    x, y = a[mask > 0].astype(np.float32), b[mask > 0].astype(np.float32)
    if len(x) < 50:
        return 0.0
    x, y = x - x.mean(), y - y.mean()
    return float(x @ y) / max(1e-6, float(np.linalg.norm(x) * np.linalg.norm(y)))


def settled(real: np.ndarray, want: np.ndarray, mask: np.ndarray) -> np.ndarray:
    """The found part moved by the last fraction of a pixel, so fine detail lies on itself."""
    try:
        _, move = cv2.findTransformECC(real, want, np.eye(2, 3, dtype=np.float32), cv2.MOTION_AFFINE,
                                       (cv2.TERM_CRITERIA_EPS | cv2.TERM_CRITERIA_COUNT, 40, 1e-4), mask, 5)
    except cv2.error:
        return want
    if np.abs(move - np.eye(2, 3)).max() > 8:
        return want
    return cv2.warpAffine(want, move, (real.shape[1], real.shape[0]), flags=cv2.INTER_LINEAR | cv2.WARP_INVERSE_MAP, borderMode=cv2.BORDER_REPLICATE)


def alien(real: np.ndarray, want: np.ndarray, mask: np.ndarray) -> int:
    """The largest group of neighbouring blocks that show something else than the shot does."""
    want = settled(real, want, mask)
    real, want = cv2.GaussianBlur(real, (0, 0), 1.5), cv2.GaussianBlur(want, (0, 0), 1.5)
    rows, cols = real.shape[0] // CELL, real.shape[1] // CELL
    bad = np.zeros((rows, cols), np.uint8)
    for r in range(rows):
        for c in range(cols):
            at = slice(r * CELL, (r + 1) * CELL), slice(c * CELL, (c + 1) * CELL)
            m, a, b = mask[at], real[at], want[at]
            if (m > 0).mean() < 0.7 or max(a.std(), b.std()) < FLAT * 1.6:
                continue
            far = float(np.abs(a.astype(np.float32) - b)[m > 0].mean())  # grain of asphalt differs, but not in brightness
            bad[r, c] = likeness(a, b, m) < 0.3 and far > STRANGE
    count, _, stats, _ = cv2.connectedComponentsWithStats(bad, connectivity=4)
    return int(stats[1:, cv2.CC_STAT_AREA].max()) if count > 1 else 0


def hidden(cut: dict[str, Any], frame: int, words: np.ndarray, stickers: dict[str, Any]) -> np.ndarray:
    """255 where only the shot may be seen: no words, no host, no planned sticker."""
    free = np.where(words > 0.02, 0, 255).astype(np.uint8)
    free = cv2.erode(free, np.ones((9, 9)))
    ms = frame * 1000 / FPS_OUT
    boxes = [(x - w * 0.22, y - h * 0.14, w * 1.44, h * 1.28) for x, y, w, h in cut.get("boxes") or []]
    for name, span in stickers.items():
        if span[0] - 100 <= ms <= span[1] + 100:
            boxes += STICKERS.get(name, [])
    for x, y, w, h in boxes:
        free[max(0, round(y)):max(0, round(y + h)), max(0, round(x)):max(0, round(x + w))] = 0
    return free


def shot_at(cut: dict[str, Any], frame: int, real: np.ndarray, words: np.ndarray, stickers: dict[str, Any]) -> tuple[str, float]:
    """ok, bad or unknown, with the likeness. A foreign picture on the right shot is bad with a negative value."""
    free = hidden(cut, frame, words, stickers)
    small, mask = shrink(real, FINE), shrink(free, FINE)
    mask = np.where(mask > 250, 255, 0).astype(np.uint8)
    sources = frame_of(str(cut.get("shot_path") or ""), frame - int(cut["first"]))
    if (mask > 0).mean() < 0.15 or not sources:
        return "unknown", 0.0
    if small[mask > 0].std() < FLAT:  # an empty picture instead of a rich shot is not that shot
        return ("bad" if min(x.std() for x in sources) > 4 * FLAT else "unknown"), 0.0
    tiny, light = shrink(real, COARSE), np.where(shrink(free, COARSE) > 250, 255, 0).astype(np.uint8)
    best: tuple[float, np.ndarray | None, np.ndarray] = (-1.0, None, mask)
    zooms = [round(0.98 + 0.03 * i, 2) for i in range(12)]
    _, zoom = max(_search(tiny, light, x, COARSE, zooms)[:2] for x in sources[::max(1, len(sources) // 2)])  # the neighbours share it
    rough = [(*_search(tiny, light, x, COARSE, [zoom - 0.03, zoom])[:2], k) for k, x in enumerate(sources)]
    for _, z, k in sorted(rough, reverse=True)[:2]:
        source = sources[k]
        score, _, part = _search(small, mask, source, FINE, [z - 0.015, z, z + 0.015])
        if part is not None and score > best[0]:
            best = score, part, mask
        whole, where = _filled(source, FINE)
        both = cv2.bitwise_and(mask, where)
        if (score := likeness(small, whole, both)) > best[0]:
            best = score, whole, both
    score, want, mask = best
    if want is None:
        return "unknown", 0.0
    if score < OTHER:
        return "bad", score
    if alien(small, want, mask) >= ALIEN:
        return "bad", -score
    return ("ok" if score >= SAME else "unknown"), score
