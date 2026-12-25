"""Advisory text locations on existing stills. No OCR transcription or rejection."""

from __future__ import annotations

import hashlib
import json
from pathlib import Path
from typing import Any

import shots

Box = list[int]  # [left, top, right, bottom] in thousandths of the source frame
SIZE = (384, 224)
LIMIT = 12


def summarize(views: list[list[Box]], middle: list[Box]) -> dict[str, Any]:
    """A single sign is not evidence of permanent subtitles or a game overlay."""
    hits = sum(bool(view) for view in views)
    captions = corners = 0
    for boxes in views:
        captions += any(
            t + b >= 1280 and l <= 500 <= r and r - l >= 250 and b - t <= 260 for l, t, r, b in boxes
        )
        corners += any(
            (r < 435 or l > 565) and (b < 290 or t > 710) and b - t < 180 for l, t, r, b in boxes
        )
    label = "text" if hits else "clear"
    if captions >= 2:
        label = "captions"
    elif corners >= 2:
        label = "hud"
    return {"label": label, "frames": len(views), "hits": hits, "boxes": middle}


class Detector:
    def __init__(self, root: Path) -> None:
        import cv2 as cv
        import numpy as np

        spec = json.loads((root / "config" / "ppocr.json").read_text("utf8"))
        folder = root / "tools" / "models" / "opencv"
        model = folder / spec["model"]
        if (model.resolve().parent != folder.resolve() or model.is_symlink()
                or model.stat().st_size != spec["size_bytes"]):
            raise ValueError("PP-OCR: unexpected model")
        blob = model.read_bytes()
        if hashlib.sha256(blob).hexdigest() != spec["sha256"]:
            raise ValueError("PP-OCR: incorrect SHA-256")
        cv.setNumThreads(2)
        net = cv.dnn.readNetFromONNX(np.frombuffer(blob, np.uint8))
        det = cv.dnn_TextDetectionModel_DB(net)
        det.setPreferableBackend(cv.dnn.DNN_BACKEND_OPENCV)
        det.setBinaryThreshold(0.3)
        det.setPolygonThreshold(0.5)
        det.setUnclipRatio(2.0)
        det.setMaxCandidates(200)
        det.setInputSize(SIZE)
        det.setInputMean((123.675, 116.28, 103.53))
        det.setInputScale(1.0 / 255.0 / np.array([0.229, 0.224, 0.225]))
        self.model = det

    def detect(self, path: Path) -> list[Box]:
        import cv2 as cv
        import numpy as np

        if not path.is_file() or path.stat().st_size > 4_194_304:
            raise ValueError("missing or oversized thumbnail")
        img = cv.imread(str(path))
        if img is None:
            raise ValueError("unreadable thumbnail")
        regions, _ = self.model.detect(cv.resize(img, SIZE))
        out = []
        for region in regions[:LIMIT]:
            points = np.clip(np.rint(np.asarray(region).reshape(-1, 2) * 1000 / SIZE), 0, 1000).astype(int)
            rect = points.min(axis=0).tolist() + points.max(axis=0).tolist()
            if rect[0] < rect[2] and rect[1] < rect[3]:
                out.append(rect)
        return out

    def inspect(self, thumb: Path) -> dict[str, Any]:
        first, mid, last = shots.samples(thumb)
        center = self.detect(mid)
        views = [center]
        for extra in (first, last):
            if extra.is_file() and not extra.is_symlink():
                views.append(self.detect(extra))
        return summarize(views, center)


def analyze(root: Path, rows: list[dict[str, Any]]) -> str:
    """Load one network per batch. Missing weights or broken JPEGs must not break Vision."""
    if not rows:
        return ""
    try:
        detector = Detector(root)
    except Exception:  # noqa: BLE001 — OpenCV raises its own backend-specific exceptions
        return "PP-OCR недоступний, продовжую без підказок"
    missed = 0
    for row in rows:
        try:
            row["text_hint"] = detector.inspect(Path(row["thumb_path"]))
        except Exception:  # noqa: BLE001
            missed += 1
    return f"PP-OCR пропустив {missed} кадрів" if missed else ""
