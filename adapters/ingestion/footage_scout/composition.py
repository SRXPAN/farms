"""Foreign text of a donor clip as the viewer sees it after the vertical render. Local only."""

from __future__ import annotations

import subprocess
from pathlib import Path
from typing import Any

import shots
import text_hints

OUT_W, OUT_H = 1080, 1920
Box = list[int]  # thousandths of the frame


def visible(box: Box, width: int, height: int, layout: str | list[int]) -> Box | None:
    """Move a box of the source frame into the finished 9:16 frame, None when it is cut off. layout is a name or the
    place [x, y, w, h] where the renderer has put the whole source."""
    if isinstance(layout, list):
        dx, dy, width, height = layout
        scale = 1.0
    else:
        pick = max if layout == "center_crop" else min
        scale = pick(OUT_W / width, OUT_H / height)
        dx, dy = (OUT_W - width * scale) / 2, (OUT_H - height * scale) / 2
    left, top, right, bottom = box
    out = [
        round((dx + left / 1000 * width * scale) / OUT_W * 1000), round((dy + top / 1000 * height * scale) / OUT_H * 1000),
        round((dx + right / 1000 * width * scale) / OUT_W * 1000), round((dy + bottom / 1000 * height * scale) / OUT_H * 1000),
    ]
    out = [min(1000, max(0, v)) for v in out]
    return out if out[2] - out[0] > 10 and out[3] - out[1] > 5 else None


def judge(views: list[list[Box]], width: int, height: int, layout: str | list[int], band: tuple[int, int]) -> dict[str, Any]:
    """Text in two of three frames is a part of the picture, not a passing sign. band holds our captions."""
    seen = [[b for b in (visible(x, width, height, layout) for x in view) if b] for view in views]
    clash = sum(any(b[1] < band[1] and b[3] > band[0] and b[2] - b[0] >= 120 for b in view) for view in seen)
    kept = [view for view in views if view]
    return {"frames": len(views), "text": sum(map(bool, seen)), "clash": clash >= 2,
            "label": text_hints.summarize(views, [])["label"] if kept else "clear"}


def inspect(root: Path, p: dict[str, Any], workdir: Path) -> dict[str, Any]:
    clip = Path(str(p["clip"])).resolve(strict=True)
    clip.relative_to(root)  # only files of the farm
    start, end = float(p["start_sec"]), float(p["end_sec"])
    if not 0 <= start < end:
        raise ValueError("invalid window")
    probe = subprocess.run(
        ["ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries", "stream=width,height", "-of", "csv=p=0", str(clip)],
        capture_output=True, text=True, timeout=12, check=True)
    width, height = (int(v) for v in probe.stdout.strip().splitlines()[0].split(",")[:2])
    detector = text_hints.Detector(root)
    workdir.mkdir(parents=True, exist_ok=True)
    views = []
    for i, part in enumerate((0.08, 0.5, 0.92)):
        frame = workdir / f"composition_{i}.jpg"
        try:
            shots.ffmpeg(["-nostdin", "-ss", f"{start + (end - start) * part:.2f}", "-i", str(clip), "-map", "0:v:0",
                          "-vf", "scale=640:-2", "-frames:v", "1", "-q:v", "3", str(frame)])
            if frame.is_file():
                views.append(detector.detect(frame))
        finally:
            frame.unlink(missing_ok=True)
    if not views:
        raise ValueError("no frames")
    low, high = (int(v) for v in p.get("captions_band") or (650, 760))
    placed = p.get("placed")
    place = [int(v) for v in placed] if isinstance(placed, list) and len(placed) == 4 else "blur_fill"
    return judge(views, width, height, place, (low, high))
