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

# Where the camera looks inside the used part of a shot (OSS #4: follow the subject, reset at cuts).
PATH_POINTS_SHORT = (0.15, 0.5, 0.85)
PATH_POINTS = (0.10, 0.30, 0.50, 0.70, 0.90)
# A path that moves less than this stays still: no jitter on a static subject.
STILL = 0.04
# Active-speaker dominance threshold and minimum mouth-region motion (0..255 absdiff mean).
ACTIVE_SPEAKER_RATIO = 1.35
MIN_MOUTH_MOTION = 1.0
TWO_FACE_MARGIN = 0.04

FaceBox = tuple[float, float, float, float, float, float, float, float]


def _clamp_focus(x: float) -> float:
    return round(min(0.85, max(0.15, float(x))), 3)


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


def _detect_face_boxes(cv2: Any, frame: Any, model_path: Path | None) -> list[FaceBox]:
    """Return normalized face boxes (x, y, bw, bh, cx, w, area, score) sorted by salience."""
    gh, gw = frame.shape[:2]
    if gw <= 0 or gh <= 0:
        return []
    boxes: list[FaceBox] = []
    if model_path is not None and hasattr(cv2, "FaceDetectorYN"):
        try:
            det = cv2.FaceDetectorYN.create(str(model_path), "", (gw, gh), score_threshold=0.6)
            _, faces = det.detect(frame)
            if faces is not None and len(faces) > 0:
                for f in faces:
                    fx, fy, fw, fh, score = float(f[0]), float(f[1]), float(f[2]), float(f[3]), float(f[-1])
                    if fw <= 0 or fh <= 0:
                        continue
                    boxes.append((
                        fx / gw, fy / gh, fw / gw, fh / gh,
                        (fx + fw / 2.0) / gw, fw / gw, (fw * fh) / (gw * gh), max(0.0, score),
                    ))
                if boxes:
                    return sorted(boxes, key=lambda b: b[6] * b[7], reverse=True)
        except Exception:  # noqa: BLE001 — fallback to Haar
            boxes = []
    cascade = _face_cascade()
    if cascade is not None:
        try:
            gray = cv2.cvtColor(frame, cv2.COLOR_BGR2GRAY) if len(frame.shape) == 3 else frame
            faces = cascade.detectMultiScale(gray, scaleFactor=1.15, minNeighbors=4, minSize=(28, 28))
            for x, y, fw, fh in faces:
                if fw <= 0 or fh <= 0:
                    continue
                fx, fy, ffw, ffh = float(x), float(y), float(fw), float(fh)
                boxes.append((
                    fx / gw, fy / gh, ffw / gw, ffh / gh,
                    (fx + ffw / 2.0) / gw, ffw / gw, (ffw * ffh) / (gw * gh), 0.7,
                ))
        except Exception:  # noqa: BLE001 — fallback to Sobel
            return []
    return sorted(boxes, key=lambda b: b[6] * b[7], reverse=True)


def detect_faces_with_scores(
    cv2: Any,
    frame: Any,
    model_path: Path | None = None,
) -> list[tuple[float, float, float, float]]:
    """Pure helper returning normalized face boxes (cx, w, area, score) via YuNet or Haar fallback."""
    return [(b[4], b[5], b[6], b[7]) for b in _detect_face_boxes(cv2, frame, model_path)]


def _sobel_focus_x(cv2: Any, np: Any, gray: Any) -> float:
    """Squared gradient energy centroid keeps faint background edges from pulling the crop."""
    gw = gray.shape[1]
    if gw <= 0:
        return 0.5
    gx = cv2.Sobel(gray, cv2.CV_32F, 1, 0, ksize=3)
    gy = cv2.Sobel(gray, cv2.CV_32F, 0, 1, ksize=3)
    col_energy = (gx * gx + gy * gy).mean(axis=0)
    total_e = float(col_energy.sum())
    if total_e <= 1e-3:
        return 0.5
    xs = (np.arange(gw, dtype=np.float32) + 0.5) / float(gw)
    return _clamp_focus(float((col_energy * xs).sum() / total_e))


def _smooth_path(values: list[float]) -> list[float]:
    """3-point moving average with clamped endpoints so transitions ease cleanly inside [0.15, 0.85]."""
    if not values:
        return [0.5]
    n = len(values)
    if n < 3:
        return [_clamp_focus(v) for v in values]
    out: list[float] = []
    for i in range(n):
        avg = (values[max(0, i - 1)] + values[i] + values[min(n - 1, i + 1)]) / 3.0
        out.append(_clamp_focus(avg))
    return out


def _collapse_still(path: list[float]) -> list[float]:
    if not path:
        return [0.5]
    if max(path) - min(path) < STILL:
        return [_clamp_focus(sum(path) / len(path))]
    return path


def _mouth_motion(cv2: Any, prev_gray: Any, curr_gray: Any, box: FaceBox) -> float:
    """Mean absdiff inside the lower/mouth region of a normalized face box."""
    gh, gw = curr_gray.shape[:2]
    x, y, bw, bh = box[0], box[1], box[2], box[3]
    x0 = max(0, min(gw - 1, int((x + bw * 0.15) * gw)))
    x1 = max(x0 + 1, min(gw, int((x + bw * 0.85) * gw)))
    y0 = max(0, min(gh - 1, int((y + bh * 0.55) * gh)))
    y1 = max(y0 + 1, min(gh, int((y + bh * 0.98) * gh)))
    roi_prev = prev_gray[y0:y1, x0:x1]
    roi_curr = curr_gray[y0:y1, x0:x1]
    if roi_prev.size == 0 or roi_curr.size == 0:
        return 0.0
    return float(cv2.absdiff(roi_curr, roi_prev).mean())


def _find_two_face_clusters(samples_boxes: list[list[FaceBox]]) -> tuple[dict[str, Any], dict[str, Any]] | None:
    """Cluster faces across samples and return the strongest pair that co-occurs in a frame."""
    clusters: list[dict[str, Any]] = []
    co_occur: set[tuple[int, int]] = set()
    for si, boxes in enumerate(samples_boxes):
        frame_cids: list[int] = []
        for box in boxes:
            cx, w, area, score = box[4], box[5], box[6], box[7]
            best_cid, best_dist = -1, 1e9
            for cid, c in enumerate(clusters):
                dist = abs(cx - c["mean_cx"])
                tol = max(0.10, c["mean_w"] * 0.6)
                if dist <= tol and dist < best_dist and cid not in frame_cids:
                    best_cid, best_dist = cid, dist
            if best_cid < 0:
                best_cid = len(clusters)
                clusters.append({"boxes": [], "by_sample": {}, "mean_cx": cx, "mean_w": w, "salience": 0.0})
            c = clusters[best_cid]
            c["boxes"].append(box)
            c["by_sample"][si] = box
            c["mean_cx"] = sum(b[4] for b in c["boxes"]) / len(c["boxes"])
            c["mean_w"] = sum(b[5] for b in c["boxes"]) / len(c["boxes"])
            c["mean_area"] = sum(b[6] for b in c["boxes"]) / len(c["boxes"])
            c["salience"] += area * max(score, 0.1)
            frame_cids.append(best_cid)
        for i in range(len(frame_cids)):
            for j in range(i + 1, len(frame_cids)):
                a, b = frame_cids[i], frame_cids[j]
                co_occur.add((min(a, b), max(a, b)))
    best_pair: tuple[int, int] | None = None
    best_score = -1.0
    for a, b in co_occur:
        ca, cb = clusters[a], clusters[b]
        sep = abs(ca["mean_cx"] - cb["mean_cx"])
        if sep < max(0.12, (ca["mean_w"] + cb["mean_w"]) * 0.45):
            continue
        max_area = max(ca["mean_area"], cb["mean_area"])
        if max_area <= 0 or min(ca["mean_area"], cb["mean_area"]) / max_area < 0.35:
            continue
        pair_score = ca["salience"] + cb["salience"]
        if pair_score > best_score:
            best_score = pair_score
            best_pair = (a, b)
    if best_pair is None:
        return None
    left, right = clusters[best_pair[0]], clusters[best_pair[1]]
    if left["mean_cx"] > right["mean_cx"]:
        left, right = right, left
    for c in (left, right):
        c["max_w"] = max(b[5] for b in c["boxes"])
        c["mean_box"] = tuple(sum(b[k] for b in c["boxes"]) / len(c["boxes"]) for k in range(8))
    return left, right


def _resolve_two_faces(
    cv2: Any,
    grays: list[Any],
    samples_boxes: list[list[FaceBox]],
    crop_width_frac: float,
) -> dict[str, Any] | None:
    pair = _find_two_face_clusters(samples_boxes)
    if pair is None:
        return None
    left, right = pair
    n = len(grays)
    winners: list[str | None] = [None]
    total_l = total_r = 0.0
    for i in range(1, n):
        bl = left["by_sample"].get(i, left["mean_box"])
        br = right["by_sample"].get(i, right["mean_box"])
        el = _mouth_motion(cv2, grays[i - 1], grays[i], bl)
        er = _mouth_motion(cv2, grays[i - 1], grays[i], br)
        total_l += el
        total_r += er
        hi, lo = (el, er) if el >= er else (er, el)
        if hi > MIN_MOUTH_MOTION and (hi / max(lo, 1e-3)) >= ACTIVE_SPEAKER_RATIO:
            winners.append("left" if el >= er else "right")
        else:
            winners.append(None)

    active_set = {w for w in winners[1:] if w is not None}
    if active_set == {"left", "right"}:
        first_w = next(w for w in winners[1:] if w is not None)
        chosen: list[str] = [first_w]
        for i in range(1, n):
            chosen.append(winners[i] if winners[i] is not None else chosen[-1])
        raw_path = [
            (left if c == "left" else right)["by_sample"].get(i, (left if c == "left" else right)["mean_box"])[4]
            for i, c in enumerate(chosen)
        ]
        return {"mode": "crop", "path": _collapse_still(_smooth_path(raw_path)), "two_face_ambiguous": False}

    if n > 1:
        avg_l, avg_r = total_l / (n - 1), total_r / (n - 1)
        hi, lo = (avg_l, avg_r) if avg_l >= avg_r else (avg_r, avg_l)
        if hi > MIN_MOUTH_MOTION and (hi / max(lo, 1e-3)) >= ACTIVE_SPEAKER_RATIO:
            dom = left if avg_l >= avg_r else right
            raw_path = [dom["by_sample"].get(i, dom["mean_box"])[4] for i in range(n)]
            return {"mode": "crop", "path": _collapse_still(_smooth_path(raw_path)), "two_face_ambiguous": False}

    left_edge = min(left["mean_cx"] - left["max_w"] / 2.0, right["mean_cx"] - right["max_w"] / 2.0)
    right_edge = max(left["mean_cx"] + left["max_w"] / 2.0, right["mean_cx"] + right["max_w"] / 2.0)
    if (right_edge - left_edge) + TWO_FACE_MARGIN <= crop_width_frac:
        mid = _clamp_focus((left["mean_cx"] + right["mean_cx"]) / 2.0)
        return {"mode": "crop", "path": [mid], "two_face_ambiguous": False}
    return {"mode": "blur_fill", "path": [0.5], "two_face_ambiguous": True}


def detect_framing(
    shot_path: Path,
    used_frames: int | None = None,
    project_root: Path | None = None,
    yunet_path: Path | None = None,
) -> dict[str, Any]:
    """Analyze a shot independently and return crop/blur_fill mode, focus path, and ambiguity flag."""
    default = {"mode": "crop", "path": [0.5], "two_face_ambiguous": False}
    cap = None
    try:
        import cv2
        import numpy as np

        cap = cv2.VideoCapture(str(shot_path))
        if not cap.isOpened():
            return default
        total = int(cap.get(cv2.CAP_PROP_FRAME_COUNT) or 0)
        span = min(total, used_frames) if used_frames and total > 0 else total
        model_path = _resolve_yunet_path(project_root=project_root, yunet_path=yunet_path)
        fracs = PATH_POINTS if span >= 8 else (PATH_POINTS_SHORT if span > 4 else (0.5,))
        grays: list[Any] = []
        samples_boxes: list[list[FaceBox]] = []
        crop_width_frac = (9.0 / 16.0) / (16.0 / 9.0)
        for frac in fracs:
            cap.set(cv2.CAP_PROP_POS_FRAMES, int(span * frac))
            ok, frame = cap.read()
            if not ok or frame is None or frame.shape[1] <= 0:
                continue
            oh, ow = frame.shape[:2]
            if oh > 0:
                crop_width_frac = min(1.0, (9.0 / 16.0) / (float(ow) / float(oh)))
            if ow > 320:
                scale = 320.0 / ow
                frame = cv2.resize(frame, (320, max(1, int(oh * scale))))
            grays.append(cv2.cvtColor(frame, cv2.COLOR_BGR2GRAY))
            samples_boxes.append(_detect_face_boxes(cv2, frame, model_path))
        if not grays:
            return default

        two_face = _resolve_two_faces(cv2, grays, samples_boxes, crop_width_frac)
        if two_face is not None:
            return two_face

        raw_path = [
            _clamp_focus(boxes[0][4]) if boxes else _sobel_focus_x(cv2, np, gray)
            for gray, boxes in zip(grays, samples_boxes, strict=True)
        ]
        return {"mode": "crop", "path": _collapse_still(_smooth_path(raw_path)), "two_face_ambiguous": False}
    except Exception:  # noqa: BLE001 — never fail a render over smart-crop heuristics
        return default
    finally:
        if cap is not None:
            with suppress(Exception):
                cap.release()


def detect_focus_path(
    shot_path: Path,
    used_frames: int | None = None,
    project_root: Path | None = None,
    yunet_path: Path | None = None,
) -> list[float]:
    """Subject centers at PATH_POINTS (or PATH_POINTS_SHORT) of the used frames; one value when still."""
    return list(detect_framing(
        shot_path, used_frames=used_frames, project_root=project_root, yunet_path=yunet_path
    )["path"])


def detect_focus_x(
    shot_path: Path,
    project_root: Path | None = None,
    yunet_path: Path | None = None,
) -> float:
    """Return normalized horizontal subject center in [0.15, 0.85] (0.5 = center) of the middle frame."""
    path = detect_focus_path(shot_path, project_root=project_root, yunet_path=yunet_path)
    return path[len(path) // 2]
