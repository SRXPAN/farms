"""Lightweight CPU smart 9:16 horizontal focus detector (OpenCV Haar face + edge salience fallback).

Runs strictly on CPU (~5–15 ms per shot) with zero GPU/CUDA requirements and gracefully returns
0.5 (exact horizontal center) whenever OpenCV is unavailable or a frame has no clear subject.
"""

from __future__ import annotations

from contextlib import suppress
from pathlib import Path

_CASCADE = None
_CASCADE_LOADED = False


def _face_cascade():
    global _CASCADE, _CASCADE_LOADED
    if _CASCADE_LOADED:
        return _CASCADE
    _CASCADE_LOADED = True
    try:
        import cv2

        xml = Path(cv2.data.haarcascades) / "haarcascade_frontalface_default.xml"
        if xml.is_file():
            det = cv2.CascadeClassifier(str(xml))
            if not det.empty():
                _CASCADE = det
    except Exception:  # noqa: BLE001 — fallback to center/salience
        _CASCADE = None
    return _CASCADE


def detect_focus_x(shot_path: Path) -> float:
    """Return normalized horizontal subject center in [0.15, 0.85] (0.5 = center)."""
    cap = None
    try:
        import cv2
        import numpy as np

        cap = cv2.VideoCapture(str(shot_path))
        if not cap.isOpened():
            return 0.5
        total = int(cap.get(cv2.CAP_PROP_FRAME_COUNT) or 0)
        if total > 4:
            cap.set(cv2.CAP_PROP_POS_FRAMES, total // 2)
        ok, frame = cap.read()
        if not ok or frame is None:
            cap.set(cv2.CAP_PROP_POS_FRAMES, 0)
            ok, frame = cap.read()
        if not ok or frame is None or frame.shape[1] <= 0:
            return 0.5

        h, w = frame.shape[:2]
        if w > 320:
            scale = 320.0 / w
            frame = cv2.resize(frame, (320, max(1, int(h * scale))))
        gray = cv2.cvtColor(frame, cv2.COLOR_BGR2GRAY)
        gw = gray.shape[1]

        # 1. Frontal face priority (portraits / talking subjects).
        cascade = _face_cascade()
        if cascade is not None:
            faces = cascade.detectMultiScale(gray, scaleFactor=1.15, minNeighbors=4, minSize=(28, 28))
            if len(faces) > 0:
                x, _, fw, _ = max(faces, key=lambda b: int(b[2]) * int(b[3]))
                cx = (float(x) + float(fw) / 2.0) / float(gw)
                return round(min(0.85, max(0.15, cx)), 3)

        # 2. Squared gradient energy keeps many faint background edges (e.g.
        # a grid) from pulling the crop away from a high-contrast subject.
        gx = cv2.Sobel(gray, cv2.CV_32F, 1, 0, ksize=3)
        gy = cv2.Sobel(gray, cv2.CV_32F, 0, 1, ksize=3)
        col_energy = (gx * gx + gy * gy).mean(axis=0)
        total_e = float(col_energy.sum())
        if total_e <= 1e-3:
            return 0.5
        xs = (np.arange(gw, dtype=np.float32) + 0.5) / float(gw)
        cx = float((col_energy * xs).sum() / total_e)
        return round(min(0.85, max(0.15, cx)), 3)
    except Exception:  # noqa: BLE001 — never fail a render over smart-crop heuristics
        return 0.5
    finally:
        if cap is not None:
            with suppress(cv2.error, OSError):
                cap.release()
