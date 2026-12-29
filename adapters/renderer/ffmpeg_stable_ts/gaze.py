"""What holds the eye in a shot, so the host in the corner does not stand on it.

No model is asked: the thing a shot is about differs from the edges of the frame, has more detail and rarely stands at the
very border. This tells where it is, not what it is: whether the shot suits the words is decided by the check of the video.
"""

from __future__ import annotations

from collections.abc import Iterator
from typing import Any

import cv2
import numpy as np

from smart_crop import PATH_POINTS, PATH_POINTS_SHORT

STEP = 10  # one cell of the map in pixels of the finished frame
PART = 0.2  # the share of the frame that is taken for the main thing
Box = tuple[int, int, int, int]


def seen(s: dict[str, Any], framing: dict[str, Any]) -> Iterator[tuple[np.ndarray, float, float, float]]:
    """Four frames of a shot with the scale and the shift the montage gives them."""
    cap = cv2.VideoCapture(str(s["shot_path"]))
    path = [float(x) for x in framing.get("path") or [0.5]]
    points = {len(PATH_POINTS): PATH_POINTS, len(PATH_POINTS_SHORT): PATH_POINTS_SHORT}.get(len(path))
    try:
        length = min(int(s.get("frames") or 0) or 1 << 30, int(cap.get(cv2.CAP_PROP_FRAME_COUNT) or 1))
        for frac in (0.1, 0.35, 0.65, 0.9):
            cap.set(cv2.CAP_PROP_POS_FRAMES, int(length * frac))
            ok, img = cap.read()
            if not ok or img is None:
                continue
            h, w = img.shape[:2]
            focus = float(np.interp(frac, points, path)) if points else path[len(path) // 2]
            if framing.get("mode") == "blur_fill":
                yield img, 1080 / w, 0.0, 960 - h * 540 / w
            else:
                cw, ch = min(w, h * 9 / 16), min(h, w * 16 / 9)
                k = 1080 / cw
                yield img, k, -max(0.0, min(w - cw, w * focus - cw / 2)) * k, -(h - ch) / 2 * k
    finally:
        cap.release()


def weights(frame: np.ndarray) -> np.ndarray:
    """How strongly every cell of a picture holds the eye. The cells sum up to one, or to zero for an even picture."""
    lab = cv2.GaussianBlur(cv2.cvtColor(frame, cv2.COLOR_BGR2LAB).astype(np.float32), (0, 0), 2)
    border = np.concatenate([lab[:8].reshape(-1, 3), lab[:, :6].reshape(-1, 3), lab[:, -6:].reshape(-1, 3)])
    other = np.linalg.norm(lab - np.median(border, axis=0), axis=2)
    grey = cv2.cvtColor(frame, cv2.COLOR_BGR2GRAY).astype(np.float32)
    detail = cv2.GaussianBlur(np.hypot(cv2.Sobel(grey, cv2.CV_32F, 1, 0), cv2.Sobel(grey, cv2.CV_32F, 0, 1)), (0, 0), 4)
    if other.max() < 12 and detail.max() < 12:
        return np.zeros(grey.shape, np.float32)
    h, w = grey.shape
    y, x = np.mgrid[0:h, 0:w]
    middle = np.exp(-0.6 * (((x - w / 2) / (w / 2)) ** 2 + ((y - h * 0.48) / (h / 2)) ** 2))
    eye = (other / max(float(other.max()), 1e-3) + detail / max(float(detail.max()), 1e-3)) * middle
    eye[eye < np.quantile(eye, 1 - PART)] = 0
    return (eye / max(float(eye.sum()), 1e-3)).astype(np.float32)


def map_of(s: dict[str, Any], framing: dict[str, Any]) -> np.ndarray | None:
    """The same for a shot as it stands in the finished frame, None when it cannot be read or has no main thing."""
    found = []
    for img, k, dx, dy in seen(s, framing):
        move = np.array([[k / STEP, 0, dx / STEP], [0, k / STEP, dy / STEP]], np.float32)
        small = cv2.warpAffine(img, move, (1080 // STEP, 1920 // STEP), flags=cv2.INTER_AREA, borderMode=cv2.BORDER_REPLICATE)
        found.append(weights(small))
    total = sum(found) if found else None
    return total / total.sum() if total is not None and total.sum() > 0 else None


def hidden(eye: np.ndarray | None, box: Box) -> float:
    """The share of the main thing behind a box of the finished frame."""
    if eye is None:
        return 0.0
    x, y, w, h = box
    return float(eye[max(0, y // STEP) : max(0, (y + h) // STEP), max(0, x // STEP) : max(0, (x + w) // STEP)].sum())
