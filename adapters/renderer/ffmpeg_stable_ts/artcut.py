"""From a flat drawing to an aligned transparent figure: background, edges, position, neck and head.

Everything works on the canvas of the mascots (640 x 760). A drawing that cannot be used raises Defect with a reason the
owner understands, so it can be drawn again instead of being glued badly."""

from __future__ import annotations

from dataclasses import dataclass
from pathlib import Path

import cv2
import numpy as np

from mascot import H, W

FLOOR, SIDE = H - 8, 28  # the feet stand here, a figure keeps this distance to the sides
REACH = 46.0  # distance in colour from the background to a sure figure


class Defect(ValueError):
    """The drawing itself is not usable. The text goes to the owner."""


@dataclass
class Figure:
    """Colour without background and its transparency, both on the canvas."""

    rgb: np.ndarray  # float32 0..255
    alpha: np.ndarray  # float32 0..1

    @property
    def solid(self) -> np.ndarray:
        return self.alpha > 0.5

    def rgba(self, mask: np.ndarray | None = None) -> np.ndarray:
        a = self.alpha if mask is None else self.alpha * mask
        out = np.dstack([np.clip(self.rgb + 0.5, 0, 255), np.clip(a * 255 + 0.5, 0, 255)]).astype(np.uint8)
        out[out[..., 3] == 0] = 0
        return out


def disk(r: int) -> np.ndarray:
    return cv2.getStructuringElement(cv2.MORPH_ELLIPSE, (2 * r + 1, 2 * r + 1))


def read(path: str | Path) -> np.ndarray:
    raw = cv2.imdecode(np.fromfile(path, dtype=np.uint8), cv2.IMREAD_COLOR)
    if raw is None or min(raw.shape[:2]) < 256 or max(raw.shape[:2]) > 4096:
        raise Defect("Зображення не читається або має непридатний розмір")
    if abs(raw.shape[1] / raw.shape[0] - W / H) > 0.02:
        raise Defect("Малюнок має інші пропорції, ніж полотно персонажа")
    return cv2.cvtColor(raw, cv2.COLOR_BGR2RGB)


def ground(rgb: np.ndarray) -> np.ndarray:
    """The colour of the background: what the frame of the picture is made of."""
    b = max(4, rgb.shape[1] // 64)
    rim = np.concatenate([rgb[:b].reshape(-1, 3), rgb[:, :b].reshape(-1, 3), rgb[:, -b:].reshape(-1, 3)]).astype(np.float32)
    colour = np.median(rim, axis=0)
    if np.mean(np.linalg.norm(rim - colour, axis=1) > REACH) > 0.08:
        raise Defect("Тло не однотонне або персонаж торкається краю")
    return colour


def cutout(rgb: np.ndarray, back: np.ndarray) -> Figure:
    """Take the background away, also between an arm and the body, and clean its colour from the edge."""
    img = rgb.astype(np.float32)
    far = np.linalg.norm(cv2.GaussianBlur(img, (3, 3), 0) - back, axis=2)
    sure = (far > REACH).astype(np.uint8)
    sure = cv2.morphologyEx(sure, cv2.MORPH_OPEN, disk(1))
    # Small spots of the background colour inside the figure are paint, larger ones are holes.
    count, marks, stats, _ = cv2.connectedComponentsWithStats(1 - sure, connectivity=4)
    for i in range(1, count):
        x, y, w, h, area = stats[i]
        if area < 90 and x > 0 and y > 0 and x + w < sure.shape[1] and y + h < sure.shape[0]:
            sure[marks == i] = 1
    core = cv2.erode(sure, disk(2)).astype(bool)
    edge = cv2.dilate(sure, disk(1)).astype(bool) & ~core
    alpha = core.astype(np.float32)
    if core.any():
        # The colour of the figure beside an edge point tells how much of the background is mixed into it.
        weight = cv2.GaussianBlur(core.astype(np.float32), (0, 0), 2.2)
        inside = cv2.GaussianBlur(img * core[..., None], (0, 0), 2.2) / np.maximum(weight, 1e-4)[..., None]
        way = inside - back
        part = np.sum((img - back) * way, axis=2) / np.maximum(np.sum(way * way, axis=2), 1)
        alpha = np.where(edge, np.clip(part, 0, 1), alpha)
        a = np.maximum(alpha, 0.08)[..., None]
        clean = np.where(edge[..., None], np.clip((img - (1 - a) * back) / a, 0, 255), img)
        img = np.where((edge & (alpha < 0.35))[..., None], np.clip(inside, 0, 255), clean)
    return Figure(img.astype(np.float32), np.where(alpha < 0.04, 0, alpha).astype(np.float32))


def largest(mask: np.ndarray) -> np.ndarray:
    count, marks, stats, _ = cv2.connectedComponentsWithStats(mask.astype(np.uint8), connectivity=8)
    if count < 2:
        return np.zeros_like(mask, bool)
    return marks == 1 + int(np.argmax(stats[1:, cv2.CC_STAT_AREA]))


def seat(rgb: np.ndarray, back: np.ndarray) -> np.ndarray:
    """How the first drawing is put on the canvas. Every other drawing of the character uses the same transform."""
    mask = largest(cutout(rgb, back).solid)
    if mask.mean() < 0.08:
        raise Defect("Персонажа не видно або він замалий")
    ys, xs = np.nonzero(mask)
    top, bottom, left, right = ys.min(), ys.max(), xs.min(), xs.max()
    if top < 3 or left < 3 or right > mask.shape[1] - 4 or bottom > mask.shape[0] - 3:
        raise Defect("Персонаж обрізаний краєм малюнка")
    whole = W / rgb.shape[1]
    k = min((FLOOR - 24) / (bottom - top + 1), (W - 2 * SIDE - 120) / (right - left + 1), whole * 1.35)
    k = max(k, min(whole, (W - 2 * SIDE) / (right - left + 1), (FLOOR - 12) / (bottom - top + 1)))
    return np.float32([[k, 0, W / 2 - k * (left + right) / 2], [0, k, FLOOR - k * bottom]])


def place(rgb: np.ndarray, to: np.ndarray, back: np.ndarray) -> np.ndarray:
    return cv2.warpAffine(rgb, to, (W, H), flags=cv2.INTER_AREA, borderMode=cv2.BORDER_CONSTANT, borderValue=tuple(float(v) for v in back))


def grey(rgb: np.ndarray) -> np.ndarray:
    return cv2.GaussianBlur(cv2.cvtColor(np.clip(rgb, 0, 255).astype(np.uint8), cv2.COLOR_RGB2GRAY), (5, 5), 0).astype(np.float32) / 255


def align(base: np.ndarray, new: np.ndarray, where: np.ndarray) -> tuple[np.ndarray, float, float]:
    """Move a drawing so that the given place lies where it lies in the first one. Returns picture, likeness and shift."""
    a, b = grey(base), grey(new)
    m = np.eye(2, 3, dtype=np.float32)
    try:
        like, m = cv2.findTransformECC(a, b, m, cv2.MOTION_AFFINE, (cv2.TERM_CRITERIA_EPS | cv2.TERM_CRITERIA_COUNT, 80, 1e-5), where.astype(np.uint8), 5)
    except cv2.error:
        raise Defect("Персонаж не схожий на вибраний: положення голови не знайдено") from None
    ys, xs = np.nonzero(where)
    spot = np.array([xs.mean(), ys.mean(), 1.0])
    shift = float(np.linalg.norm(m @ spot - spot[:2]))
    size = float(np.sqrt(abs(np.linalg.det(m[:, :2]))))
    # A closed eye alone takes a sixth of the likeness away. How much of the head has changed is counted separately.
    if like < 0.6 or shift > 70 or not 0.88 < size < 1.14 or abs(m[0, 1]) + abs(m[1, 0]) > 0.2:
        raise Defect("Персонаж змінився або став інакше, шари не збігаються")
    back = np.median(np.concatenate([new[:4].reshape(-1, 3), new[:, :4].reshape(-1, 3)]), axis=0)
    out = cv2.warpAffine(new, m, (W, H), flags=cv2.INTER_LINEAR | cv2.WARP_INVERSE_MAP, borderMode=cv2.BORDER_CONSTANT, borderValue=tuple(float(v) for v in back))
    return out, float(like), shift


def run_at(row: np.ndarray, x: int) -> tuple[int, int]:
    """The piece of a figure in one row around the middle."""
    if not row[x]:
        near = np.nonzero(row)[0]
        if not len(near):
            return x, x
        x = int(near[np.argmin(abs(near - x))])
    left, right = x, x
    while left > 0 and row[left - 1]:
        left -= 1
    while right < len(row) - 1 and row[right + 1]:
        right += 1
    return left, right


def neck_of(solid: np.ndarray, below: int = 0) -> tuple[int, int]:
    """The narrowest row between the face and the belly."""
    ys, xs = np.nonzero(solid)
    top, tall = ys.min(), ys.max() - ys.min()
    middle = int(np.median(xs[ys < top + tall * 0.45]))
    first, last = max(int(top + tall * 0.3), below + 6), int(top + tall * 0.76)
    if last - first < 12:
        raise Defect("Не видно, де закінчується голова")
    wide = np.array([np.subtract(*run_at(solid[y], middle)[::-1]) for y in range(first, last)], np.float32)
    wide = np.convolve(np.pad(wide, 3, mode="edge"), np.ones(7) / 7, mode="valid")
    y = first + int(np.argmin(wide))
    left, right = run_at(solid[y], middle)
    return (left + right) // 2, y


def head_of(solid: np.ndarray, neck: tuple[int, int]) -> np.ndarray:
    """The head without a wing, a tail or a hand beside it, which stay with the body."""
    y = neck[1]
    part = solid.copy()
    part[y:] = False
    thin = cv2.erode(part.astype(np.uint8), disk(7))
    count, marks, stats, _ = cv2.connectedComponentsWithStats(thin, connectivity=4)
    if count < 2:
        raise Defect("Голову не вдалося відокремити")
    core = marks == 1 + int(np.argmax(stats[1:, cv2.CC_STAT_AREA]))
    head = cv2.dilate(core.astype(np.uint8), disk(9)).astype(bool) & part
    # Thin parts that grow only out of the head: antennas, ears, hair, horns.
    others = part & ~head
    low = np.zeros_like(part)
    low[max(0, y - 3):y] = True
    count, marks = cv2.connectedComponents(others.astype(np.uint8), connectivity=8)
    near = cv2.dilate(head.astype(np.uint8), disk(2)).astype(bool)
    for i in range(1, count):
        piece = marks == i
        if (piece & near).any() and not (piece & low).any():
            head |= piece
    if head.mean() < 0.02:
        raise Defect("Голова замала для міміки")
    return head
