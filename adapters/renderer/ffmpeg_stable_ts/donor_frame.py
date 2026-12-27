"""How a donor clip stands in the vertical frame. Nothing of its picture is stretched, cut away or covered: black
bars go, an empty side may go, and everything else is shown whole on a drawn background."""

from __future__ import annotations

from pathlib import Path
from typing import Any

import cv2
import numpy as np

import backdrop
from layout import subtitle_top
from smart_crop import _detect_face_boxes, _resolve_yunet_path

W, H = 1080, 1920
WIDE = 480  # the frames are looked at in this width
TIMES = (0.06, 0.24, 0.42, 0.6, 0.78, 0.94)
DARK = 28  # brighter than this is a picture, not a bar
CELL = 24
MURKY = 40
QUIET = 6.0  # mean gradient of a cell without anything to see, a blurred filler included
ENOUGH = 0.7  # a picture that fills this share of the screen is a full scene
HOOK_END = 470


def _views(path: Path, start: float, seconds: float) -> list[np.ndarray]:
    cap, out = cv2.VideoCapture(str(path)), []
    try:
        for part in TIMES:
            cap.set(cv2.CAP_PROP_POS_MSEC, (start + seconds * part) * 1000)
            ok, img = cap.read()
            if ok and img is not None:
                h, w = img.shape[:2]
                out.append(cv2.resize(img, (WIDE, max(2, round(h * WIDE / w))), interpolation=cv2.INTER_AREA))
    finally:
        cap.release()
    return out


def _inside(lit: np.ndarray) -> tuple[int, int]:
    found = np.flatnonzero(lit)
    return (int(found[0]), int(found[-1]) + 1) if len(found) else (0, len(lit))


def picture(views: list[np.ndarray]) -> tuple[int, int, int, int]:
    """The part of the frame that is not a black bar in any of the views."""
    bright = np.max([cv2.cvtColor(v, cv2.COLOR_BGR2GRAY) for v in views], axis=0)
    h, w = bright.shape
    top, bottom = _inside(np.percentile(bright, 98, axis=1) > DARK)
    left, right = _inside(np.percentile(bright, 98, axis=0) > DARK)
    if (right - left) * (bottom - top) < 0.15 * w * h:  # a dark film, not bars
        return 0, 0, w, h
    return left, top, right, bottom


def quiet_sides(views: list[np.ndarray], box: tuple[int, int, int, int]) -> int | None:
    """Left edge of a 9:16 window that leaves nothing outside: no detail, no mark in a corner, no face."""
    left, top, right, bottom = box
    width = round((bottom - top) * 9 / 16)
    if width >= right - left:
        return None
    parts = [v[top:bottom, left:right] for v in views]
    if np.mean(parts) < MURKY:
        return None  # what is hidden in the dark is still a part of the picture
    # In colour: a red mark may be exactly as bright as the grey under it.
    edge = np.max([(np.abs(cv2.Sobel(c, cv2.CV_32F, 1, 0)) + np.abs(cv2.Sobel(c, cv2.CV_32F, 0, 1))).max(axis=2) for c in parts], axis=0) / 4
    # The border between a filler and the picture belongs to the picture.
    busy = cv2.resize(edge, (max(1, edge.shape[1] // CELL * 2), max(1, edge.shape[0] // CELL * 2)), interpolation=cv2.INTER_AREA) > QUIET
    seen = np.flatnonzero(busy.any(axis=0))
    if not len(seen):
        return None  # nothing stands out, so nobody can say what is empty
    step = edge.shape[1] / busy.shape[1]
    first, last = seen[0] * step, (seen[-1] + 1) * step
    if last - first > width + 2 * step:
        return None
    return left + round(min(max(0, (first + last - width) / 2), right - left - width))


def small_window(faces: list[list[tuple[float, ...]]]) -> bool:
    """A small face that stays in one corner of the picture is most likely a camera of another author."""
    for mine in (f for view in faces for f in view):
        x, y = mine[0] + mine[2] / 2, mine[1] + mine[3] / 2
        if mine[3] > 0.24 or 0.3 < x < 0.7 or 0.36 < y < 0.6:
            continue
        near = sum(any(abs(f[0] + f[2] / 2 - x) < 0.04 and abs(f[1] + f[3] / 2 - y) < 0.05 for f in view) for view in faces)
        if near >= max(3, round(len(faces) * 0.6)):
            return True
    return False


def plan(path: Path, start: float, seconds: float, style: dict[str, Any] | None, root: Path) -> dict[str, Any]:
    """layout, the used part of the source (thousandths), where the whole source lands on the screen and what a person must see."""
    views = _views(path, start, seconds)
    if len(views) < 3:
        raise ValueError("замало кадрів для оцінки")
    h, w = views[0].shape[:2]
    box = picture(views)
    model = _resolve_yunet_path(project_root=root)
    webcam = small_window([_detect_face_boxes(cv2, v, model) for v in views])
    layout, (left, top, right, bottom) = "whole", box
    if (right - left) / (bottom - top) > 9 / 16 / ENOUGH:
        x = None if webcam else quiet_sides(views, box)
        layout = "panel" if x is None else "crop"
        if x is not None:
            left, right = x, x + round((bottom - top) * 9 / 16)
    scale = (max if layout == "crop" else min)(W / (right - left), H / (bottom - top))
    wide, high = (right - left) * scale, (bottom - top) * scale
    x0, y0 = (W - wide) / 2, (H - high) / 2
    if layout == "panel":
        style = style or {}
        room = subtitle_top(style.get("pos_pct") or 26, style.get("size")) - 30
        if high <= room - HOOK_END:
            y0 = HOOK_END + (room - HOOK_END - high) / 2
    return {"layout": layout, "used": [round(left / w * 1000), round(top / h * 1000), round(right / w * 1000), round(bottom / h * 1000)],
            "placed": [round(x0 - left * scale), round(y0 - top * scale), round(w * scale), round(h * scale)],
            "useful_pct": round(min(wide, W) * min(high, H) / (W * H) * 100), "webcam": webcam, "frames": len(views)}


def _hole(frame: dict[str, Any]) -> tuple[int, int, int, int]:
    """Where the used part of the source stands on the screen, in even pixels."""
    left, top, right, bottom = (v / 1000 for v in frame["used"])
    _, y, w, h = frame["placed"]
    wide, high = min(W, round((right - left) * w / 2) * 2), min(H, round((bottom - top) * h / 2) * 2)
    return (W - wide) // 2, min(H - high, max(0, round(y + top * h))), wide, high


def background(folder: Path, frame: dict[str, Any]) -> Path:
    """The same dark room the drawn scenes stand in, with a window for the clip. It lies over the clip, so the
    clip leads the timing and no frame is ever left without it."""
    x, y, wide, high = _hole(frame)
    img = cv2.cvtColor(backdrop.background(backdrop.colour_of(None, ""), 0), cv2.COLOR_RGB2BGRA)
    img[y:y + high, x:x + wide, 3] = 0
    ok, data = cv2.imencode(".png", img)
    if not ok:
        raise ValueError("тло не намальовано")
    path = folder / "panel.png"
    path.write_bytes(data.tobytes())
    return path


def graph(frame: dict[str, Any]) -> str:
    """Filters from the source to a 1080x1920 picture without subtitles. A panel takes its background from input 1."""
    left, top, right, bottom = (v / 1000 for v in frame["used"])
    cut = f"crop=iw*{right - left:.3f}:ih*{bottom - top:.3f}:iw*{left:.3f}:ih*{top:.3f}," if frame["used"] != [0, 0, 1000, 1000] else ""
    if frame["layout"] == "crop":
        return f"[0:v]{cut}scale=1080:1920:force_original_aspect_ratio=increase,crop=1080:1920,setsar=1"
    if frame["layout"] == "panel":
        x, y, wide, high = _hole(frame)
        return f"[0:v]{cut}scale={wide}:{high},setsar=1,pad={W}:{H}:{x}:{y}[fg];[fg][1:v]overlay=0:0,setsar=1"
    return (f"[0:v]{cut}split[a][b];[a]scale=1080:1920:force_original_aspect_ratio=increase,crop=1080:1920,boxblur=20:8[bg];"
            "[b]scale=1080:1920:force_original_aspect_ratio=decrease:force_divisible_by=2,setsar=1[fg];"
            "[bg][fg]overlay=(W-w)/2:(H-h)/2,setsar=1")
