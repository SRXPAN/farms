"""Fact cards, numbers, comparisons, charts, timelines, titles and quotes made of checked data.

Every kind takes the same payload and the same frame. p is how far the entrance has come, 0..1: words appear at
their final value, a number never counts through values nobody has checked.
"""

from __future__ import annotations

from collections.abc import Callable
from pathlib import Path
from typing import Any

from PIL import Image

from pen import EDGE, FAINT, INK, SOFT, SURFACE, Pen, Unreadable, tint
from shapes import draw_object, draw_route

PAD = 48
LEAST = 300  # a lower card cannot hold readable data


def part(p: float, index: int, count: int) -> float:
    """Entrance of one of several items: they come one after another, all are there at p = 1."""
    if count < 2:
        return ease(p)
    start = 0.5 * index / (count - 1)
    return ease((p - start) / 0.5)


def ease(p: float) -> float:
    p = min(1.0, max(0.0, p))
    return 1 - (1 - p) ** 3


def _statement(pen: Pen, g: dict[str, Any], top: float, p: float) -> None:
    room, colour = pen.w - 2 * PAD - 30, tint(g.get("tint"))
    size, lines = pen.fit(str(g["text"]), room, pen.h - top - PAD, 62)
    y = top + (pen.h - top - PAD - len(lines) * size * 1.22) / 2
    pen.box(PAD, y, 10, len(lines) * size * 1.22 * ease(p), colour, 5)
    pen.lines(PAD + 34, y, lines, size)


def _title(pen: Pen, g: dict[str, Any], top: float, p: float) -> None:
    size, lines = pen.fit(str(g["text"]), pen.w - 2 * PAD, pen.h - top - PAD - 40, 92, True)
    y = top + (pen.h - top - PAD - len(lines) * size * 1.22 - 40) / 2
    y = pen.lines(pen.w / 2, y, lines, size, INK, True, True)
    wide = 180 * ease(p)
    pen.box(pen.w / 2 - wide / 2, y + 22, wide, 12, tint(g.get("tint")), 6)


def _quote(pen: Pen, g: dict[str, Any], top: float, p: float) -> None:
    colour, author = tint(g.get("tint")), str(g.get("from") or "")
    for x in (PAD, PAD + 46):  # two drawn marks, the same in every font
        pen.dot(x + 17, top + 30, 17, colour)
        pen.poly([(x, top + 30), (x + 6, top + 2), (x + 26, top - 14), (x + 18, top + 14)], colour)
    below = 64 if author else 0
    size, lines = pen.fit(str(g["text"]), pen.w - 2 * PAD, pen.h - top - 64 - PAD - below, 60)
    y = pen.lines(PAD, top + 64, lines, size)
    if author:
        pen.box(PAD, y + 38, 44 * ease(p), 6, colour, 3)
        small, one = pen.fit(author, pen.w - 2 * PAD - 60, 48, 36, most=1)
        pen.lines(PAD + 60, y + 41 - small * 0.61, one, small, SOFT)


def _number(pen: Pen, g: dict[str, Any], top: float, p: float) -> None:
    room, value, unit, text = pen.w - 2 * PAD, str(g["value"]), str(g.get("unit") or ""), str(g.get("text") or "")
    size, lines = pen.fit(text, room, (pen.h - top - PAD) * 0.42, 46, most=3) if text else (0, [])
    words = len(lines) * size * 1.22
    big, _ = pen.fit(value.replace(" ", "\u00a0"), room, pen.h - top - PAD - words - (60 if unit else 0) - 30, 190, True, 60, 1)
    beside = unit and pen.width(value, big, True) + 24 + pen.width(unit, 52) <= room
    height = big * 1.05 + (0 if beside or not unit else 60) + (words + 26 if lines else 0)
    y = top + (pen.h - top - PAD - height) / 2
    pen.text(PAD, y + big * 0.5, value, big, INK, True)
    if beside:
        pen.text(PAD + pen.width(value, big, True) + 24, y + big * 0.62, unit, 52, SOFT)
    y += big * 1.05
    if unit and not beside:
        small, one = pen.fit(unit, room, 60, 46, most=1)
        pen.text(PAD, y + 22, one[0], small, SOFT)
        y += 60
    pen.box(PAD, y, room * ease(p), 8, tint(g.get("tint")), 4)
    if lines:
        pen.lines(PAD, y + 26, lines, size, SOFT)


def _rows(pen: Pen, g: dict[str, Any], top: float, p: float, value_size: int, high: float) -> None:
    items, colour = g["items"], tint(g.get("tint"))
    marked = any(i.get("mark") for i in items)
    most = max(float(i["num"]) for i in items if i.get("num") is not None)
    step = (pen.h - top - PAD + 10) / len(items)
    while (wide := max(pen.width(str(i["value"]), value_size, True) for i in items)) > pen.w * 0.3 and value_size > 28:
        value_size -= 2
    beside = step < 84  # many rows: the names stand left of the bars instead of above them
    if step < 33:
        raise Unreadable("рядків забагато для цього місця")
    value_size = min(value_size, int(step * 0.9)) if beside else value_size
    label = 34 if beside else min(40, int(step * 0.3))
    names = [pen.fit(str(i["label"]), (pen.w - 2 * PAD) * (0.4 if beside else 1) - 12, step * 0.95 if beside else label * 1.4, label, smallest=22,
                     most=2 if beside else 1) for i in items]
    x = PAD + (max(pen.width(t, size) for size, lines in names for t in lines) + 20 if beside else 0)
    room = pen.w - PAD - x - wide - 24
    thick = min(high, step * 0.55 if beside else step - label * 1.5 - 14)
    pen.box(x - 3, top, 3, step * len(items) - 12, FAINT)  # the zero line every bar starts from
    for k, (i, (size, lines)) in enumerate(zip(items, names, strict=True)):
        y, on = top + k * step, bool(i.get("mark")) or not marked
        middle = y + (step - 12) / 2 if beside else y + label * 1.35 + thick / 2
        pen.lines(PAD + (0 if beside else 12), middle - len(lines) * size * 0.61 if beside else y, lines, size, INK if on else SOFT)
        length = room * float(i.get("num") or 0) / most * part(p, k, len(items))
        pen.bar(x, middle - thick / 2, length, thick, colour if on else FAINT)
        pen.text(x + length + 18, middle, str(i["value"]), value_size, INK, True)


def _bars(pen: Pen, g: dict[str, Any], top: float, p: float) -> None:
    _rows(pen, g, top, p, 40, 44)


def _compare(pen: Pen, g: dict[str, Any], top: float, p: float) -> None:
    _rows(pen, g, top, p, 72, 84)


def _timeline(pen: Pen, g: dict[str, Any], top: float, p: float) -> None:
    items, colour = g["items"], tint(g.get("tint"))
    marked, step = any(i.get("mark") for i in items), (pen.h - top - PAD + 6) / len(items)
    x = PAD + 16
    pen.path([(x, top + step / 2), (x, top + step / 2 + (len(items) - 1) * step * ease(p))], FAINT, 5)
    big = 46
    while (wide := max(pen.width(str(i.get("value") or ""), big, True) for i in items)) > pen.w * 0.42 and big > 28:
        big -= 2
    for k, i in enumerate(items):
        y, on = top + step * (k + 0.5), bool(i.get("mark")) or not marked
        if part(p, k, len(items)) <= 0.05:
            continue
        pen.dot(x, y, 15, colour if on else FAINT, SURFACE, 4)
        at = x + 40
        if wide:
            pen.text(at, y, str(i.get("value") or ""), big, INK, True)
            at += wide + 28
        size, lines = pen.fit(str(i["label"]), pen.w - PAD - at, step - 12, 38 if wide else 54, smallest=24, most=3)
        pen.lines(at, y - len(lines) * size * 0.61, lines, size, INK if on else SOFT)


KINDS: dict[str, Callable[[Pen, dict[str, Any], float, float], None]] = {
    "fact": _statement, "title": _title, "quote": _quote, "number": _number, "bars": _bars, "compare": _compare, "timeline": _timeline,
    "object": draw_object, "route": draw_route,
}


def draw(g: dict[str, Any], width: int, height: int, p: float, fonts: Path) -> Image.Image:
    """The card with its data. The surface and the words do not move, only the marks grow."""
    kind = KINDS.get(str(g.get("kind")))
    if kind is None:
        raise ValueError("невідома графіка")
    if height < LEAST:
        raise Unreadable("для графіки замало місця: опустіть субтитри")
    pen = Pen(width, height, fonts)
    pen.box(1, 1, width - 2, height - 2, SURFACE, 36, EDGE)
    top = float(PAD)
    if title := str(g.get("title") or ""):
        size, lines = pen.fit(title, width - 2 * PAD, 110, 40, most=2)
        top = pen.lines(PAD, top - 6, lines, size, SOFT) + 22
    kind(pen, g, top, p)
    return pen.done()
