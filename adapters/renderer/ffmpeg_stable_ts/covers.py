"""Captions that lie over a face, the host or a drawn card. The place of the text is a choice of the brand, so this
only tells a person where to look."""

from __future__ import annotations

from pathlib import Path
from typing import Any

from layout import covered
from stage import faces_of

HIDDEN = 0.25  # this much of a face or a card under the text is worth a look
CENTRE = (120 + 1080 - 170) / 2  # the middle between the margins of the caption style
Box = tuple[float, float, float, float]


def text_box(wide: float, rows: int, size: int, margin: int) -> Box:
    """x, y, width and height of a caption in pixels of the finished frame."""
    high = rows * size * 1.22
    return CENTRE - wide / 2, 1920 - margin - high, wide, high


def _things(scene: dict[str, Any], framing: dict[str, Any], entry: dict[str, Any], root: Path) -> list[Box]:
    if framing.get("mode") != "drawn":
        return faces_of(scene, framing, root)
    return [tuple(b) for b in (entry.get("box"), entry.get("graphic_box")) if b]


def covers(boxes: list[dict[str, Any]], scenes: list[dict[str, Any]], framings: list[dict[str, Any]], report: list[dict[str, Any]],
           root: Path) -> list[dict[str, Any]]:
    """The first caption of every shot that hides something, with its time."""
    known, out, at = {e["scene"]: e for e in report}, [], 0
    for scene, framing in zip(scenes, framings, strict=True):
        until = at + int(scene["duration_ms"])
        inside = [b for b in boxes if b["start"] < until and b["end"] > at]
        things = _things(scene, framing, known.get(scene.get("scene"), {}), root) if inside else []
        for b in inside:
            box = text_box(b["width"], b["rows"], b["size"], b["margin"])
            if any(covered(t, box) > HIDDEN for t in things):
                out.append({"at_ms": max(at, b["start"]), "text": b["text"]})
                break
        at = until
    return out
