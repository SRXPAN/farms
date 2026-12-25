"""Lightweight CPU smart 9:16 horizontal focus detector (YuNet -> Haar -> Sobel fallback).

Runs strictly on CPU with zero GPU/CUDA requirements and gracefully returns 0.5
(exact horizontal center) whenever OpenCV is unavailable or a frame has no clear subject.
"""

from __future__ import annotations

from contextlib import suppress
from pathlib import Path
from typing import Any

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


def _resolve_yunet_path(project_root: Path | None = None, yunet_path: Path | None = None) -> Path | None:
    if yunet_path is not None:
        return yunet_path if Path(yunet_path).is_file() else None
    root = project_root if project_root is not None else Path(__file__).resolve().parents[3]
    cand = root / "tools" / "models" / "opencv" / "face_detection_yunet_2023mar.onnx"
    return cand if cand.is_file() else None


def _yunet_focus_x(cv2, frame, model_path: Path) -> float | None:
    gh, gw = frame.shape[:2]
    if gw <= 0 or gh <= 0 or not hasattr(cv2, "FaceDetectorYN"):
        return None
    try:
        det = cv2.FaceDetectorYN.create(str(model_path), "", (gw, gh), score_threshold=0.6)
        _, faces = det.detect(frame)
        if faces is None or len(faces) == 0:
            return None
        best = max(faces, key=lambda f: float(f[2]) * float(f[3]) * max(0.0, float(f[-1])))
        if float(best[2]) <= 0 or float(best[3]) <= 0:
            return None
        cx = (float(best[0]) + float(best[2]) / 2.0) / float(gw)
        return round(min(0.85, max(0.15, cx)), 3)
    except Exception:  # noqa: BLE001 — fallback to Haar/Sobel
        return None


def _frame_focus(cv2: Any, np: Any, frame: Any, model_path: Path | None) -> float:
    """Normalized subject center of one frame: YuNet face, Haar face, then gradient energy."""
    h, w = frame.shape[:2]
    if w > 320:
        scale = 320.0 / w
        frame = cv2.resize(frame, (320, max(1, int(h * scale))))
    gw = frame.shape[1]
    if model_path is not None:
        yx = _yunet_focus_x(cv2, frame, model_path)
        if yx is not None:
            return yx
    gray = cv2.cvtColor(frame, cv2.COLOR_BGR2GRAY)
    cascade = _face_cascade()
    if cascade is not None:
        faces = cascade.detectMultiScale(gray, scaleFactor=1.15, minNeighbors=4, minSize=(28, 28))
        if len(faces) > 0:
            x, _, fw, _ = max(faces, key=lambda b: int(b[2]) * int(b[3]))
            cx = (float(x) + float(fw) / 2.0) / float(gw)
            return round(min(0.85, max(0.15, cx)), 3)
    # Squared gradient energy keeps faint background edges from pulling the crop.
    gx = cv2.Sobel(gray, cv2.CV_32F, 1, 0, ksize=3)
    gy = cv2.Sobel(gray, cv2.CV_32F, 0, 1, ksize=3)
    col_energy = (gx * gx + gy * gy).mean(axis=0)
    total_e = float(col_energy.sum())
    if total_e <= 1e-3:
        return 0.5
    xs = (np.arange(gw, dtype=np.float32) + 0.5) / float(gw)
    cx = float((col_energy * xs).sum() / total_e)
    return round(min(0.85, max(0.15, cx)), 3)


# Where the camera looks inside the used part of a shot (OSS #4: follow the subject, reset at cuts).
PATH_POINTS = (0.15, 0.5, 0.85)
# A path that moves less than this stays still: no jitter on a static subject.
STILL = 0.04


def detect_focus_path(
    shot_path: Path,
    used_frames: int | None = None,
    project_root: Path | None = None,
    yunet_path: Path | None = None,
) -> list[float]:
    """Subject centers at PATH_POINTS of the frames the montage uses; one value when it barely moves."""
    cap = None
    try:
        import cv2
        import numpy as np

        cap = cv2.VideoCapture(str(shot_path))
        if not cap.isOpened():
            return [0.5]
        total = int(cap.get(cv2.CAP_PROP_FRAME_COUNT) or 0)
        span = min(total, used_frames) if used_frames and total > 0 else total
        model_path = _resolve_yunet_path(project_root=project_root, yunet_path=yunet_path)
        path: list[float] = []
        for frac in PATH_POINTS if span > 4 else (0.5,):
            cap.set(cv2.CAP_PROP_POS_FRAMES, int(span * frac))
            ok, frame = cap.read()
            if ok and frame is not None and frame.shape[1] > 0:
                path.append(_frame_focus(cv2, np, frame, model_path))
        if not path:
            return [0.5]
        if max(path) - min(path) < STILL:
            return [round(sum(path) / len(path), 3)]
        return path
    except Exception:  # noqa: BLE001 — never fail a render over smart-crop heuristics
        return [0.5]
    finally:
        if cap is not None:
            with suppress(Exception):
                cap.release()


def detect_focus_x(
    shot_path: Path,
    project_root: Path | None = None,
    yunet_path: Path | None = None,
) -> float:
    """Return normalized horizontal subject center in [0.15, 0.85] (0.5 = center) of the middle frame."""
    path = detect_focus_path(shot_path, project_root=project_root, yunet_path=yunet_path)
    return path[len(path) // 2]
