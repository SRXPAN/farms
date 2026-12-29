"""Silhouettes and routes from plain geometry. They explain a thing, they never claim to show the real one."""

from __future__ import annotations

import math
from typing import Any

from pen import FAINT, INK, SOFT, SURFACE, Pen, tint

PAD = 48


class Grid:
    """Draws on a 200 x 200 field placed anywhere on the card."""

    def __init__(self, pen: Pen, x: float, y: float, size: float, colour: str) -> None:
        self.pen, self.x, self.y, self.k, self.colour = pen, x, y, size / 200, colour

    def at(self, x: float, y: float) -> tuple[float, float]:
        return self.x + x * self.k, self.y + y * self.k

    def box(self, x: float, y: float, w: float, h: float, r: float = 6, hole: bool = False) -> None:
        self.pen.box(*self.at(x, y), w * self.k, h * self.k, SURFACE if hole else self.colour, r * self.k)

    def dot(self, x: float, y: float, r: float, hole: bool = False) -> None:
        self.pen.dot(*self.at(x, y), r * self.k, SURFACE if hole else self.colour)

    def poly(self, *points: tuple[float, float], hole: bool = False) -> None:
        self.pen.poly([self.at(*p) for p in points], SURFACE if hole else self.colour)

    def line(self, *points: tuple[float, float], w: float = 8, hole: bool = False) -> None:
        self.pen.path([self.at(*p) for p in points], SURFACE if hole else self.colour, w * self.k)

    def wheel(self, x: float, y: float) -> None:
        self.dot(x, y, 20, True)
        self.dot(x, y, 15)
        self.dot(x, y, 5, True)


def _bus(g: Grid) -> None:
    g.box(8, 48, 184, 104, 18)
    for x in (22, 62, 102):
        g.box(x, 64, 32, 34, 5, True)
    g.box(144, 64, 34, 70, 5, True)
    g.wheel(52, 152)
    g.wheel(146, 152)


def _car(g: Grid) -> None:
    g.box(8, 96, 184, 50, 20)
    g.poly((44, 98), (68, 58), (130, 58), (160, 98))
    g.poly((58, 96), (74, 68), (94, 68), (94, 96), hole=True)
    g.poly((102, 96), (102, 68), (124, 68), (142, 96), hole=True)
    g.wheel(52, 146)
    g.wheel(148, 146)


def _house(g: Grid) -> None:
    g.poly((100, 22), (188, 98), (12, 98))
    g.box(34, 92, 132, 86, 4)
    g.box(84, 122, 32, 56, 4, True)
    for x in (48, 126):
        g.box(x, 110, 24, 24, 3, True)


def _person(g: Grid) -> None:
    g.dot(100, 54, 32)
    g.box(44, 98, 112, 90, 46)
    g.box(44, 150, 112, 38, 4)


def _phone(g: Grid) -> None:
    g.box(54, 12, 92, 176, 18)
    g.box(64, 32, 72, 124, 6, True)
    g.dot(100, 172, 7, True)


def _book(g: Grid) -> None:
    g.poly((98, 48), (14, 30), (14, 158), (98, 176))
    g.poly((102, 48), (186, 30), (186, 158), (102, 176))
    for y in (68, 92, 116):
        g.line((30, y - 6), (82, y + 5), w=6, hole=True)
        g.line((118, y + 5), (170, y - 6), w=6, hole=True)


def _clock(g: Grid) -> None:
    g.dot(100, 100, 88)
    g.dot(100, 100, 72, True)
    g.line((100, 100), (100, 50), w=11)
    g.line((100, 100), (134, 118), w=11)


def _coin(g: Grid) -> None:
    g.dot(100, 100, 86)
    g.dot(100, 100, 68, True)
    g.dot(100, 100, 60)
    g.box(92, 62, 16, 76, 4, True)


def _tree(g: Grid) -> None:
    g.box(90, 120, 20, 68, 4)
    for x, y, r in ((100, 58, 46), (62, 92, 38), (138, 92, 38)):
        g.dot(x, y, r)


def _bridge(g: Grid) -> None:
    g.box(4, 116, 192, 16, 4)
    for x in (48, 140):
        g.box(x, 40, 14, 136, 4)
    for cx, half in ((101, 46), (10, 45), (192, 45)):
        side = [(cx + half * t / 6, 108 - 60 * (t / 6) ** 2) for t in range(-6, 7) if 0 <= cx + half * t / 6 <= 200]
        g.line(*side, w=6)
        for x, y in side[1:-1:2]:
            g.line((x, y), (x, 118), w=4)


def _document(g: Grid) -> None:
    g.poly((40, 14), (126, 14), (162, 50), (162, 186), (40, 186))
    g.poly((126, 14), (162, 50), (126, 50), hole=True)
    for y in (82, 108, 134, 160):
        g.line((58, y), (144 if y < 160 else 108, y), w=7, hole=True)


def _bulb(g: Grid) -> None:
    g.dot(100, 78, 60)
    g.poly((66, 118), (134, 118), (122, 148), (78, 148))
    for y in (156, 170):
        g.box(78, y, 44, 9, 4)
    g.line((86, 84), (100, 100), (114, 84), w=6, hole=True)
    g.line((100, 100), (100, 136), w=6, hole=True)


def _lever(g: Grid) -> None:
    """A long arm with a hand pushing down, a short arm with a stone. The marks divide the arms two to one."""
    left, right, pivot = (6, 66), (196, 142), (132, 117)
    g.poly((pivot[0], pivot[1] + 4), (pivot[0] + 30, 186), (pivot[0] - 30, 186))
    g.line(left, right, w=13)
    for x, y in ((69, 91), (left[0] + 6, left[1] + 3), (right[0] - 8, right[1] - 3)):
        g.line((x - 5, y + 14), (x + 5, y - 14), w=5)
    g.poly((160, 118), (164, 84), (182, 76), (198, 92), (198, 134))
    g.line((22, 8), (22, 40), w=10)  # the push of the hand
    g.poly((6, 36), (38, 36), (22, 58))
    g.line((184, 64), (184, 48), w=6)  # the stone goes up, and less
    g.poly((174, 50), (194, 50), (184, 34))


def _drop(g: Grid) -> None:
    """The way of a ray in a rain drop: it bends, comes back from the far wall and leaves in separate colours."""
    g.dot(120, 100, 74)
    g.dot(120, 100, 66, True)
    # The points come from the law of refraction: the ray bends to the normal and leaves at about 138 degrees.
    into, back = (94, 39), (186, 94)
    g.line((4, 17), into, w=9)
    g.line(into, back, w=7)
    for inside, outside in (((114, 166), (46, 208)), ((107, 165), (34, 199)), ((100, 163), (24, 189))):
        g.line(back, inside, w=3)
        g.line(inside, outside, w=6)


SHAPES = {"lever": _lever, "drop": _drop, "bus": _bus, "car": _car, "house": _house, "person": _person, "phone": _phone, "book": _book, "clock": _clock, "coin": _coin,
          "tree": _tree, "bridge": _bridge, "document": _document, "bulb": _bulb}


def draw_object(pen: Pen, g: dict[str, Any], top: float, p: float) -> None:
    shape = SHAPES.get(str(g.get("shape")))
    if shape is None:
        raise ValueError("невідомий силует")
    text, room = str(g.get("text") or ""), pen.h - top - PAD
    size = min(room, 340 if text else 480)
    x = PAD + 10 if text else (pen.w - size) / 2
    y = top + (room - size) / 2
    shape(Grid(pen, x, y, size, tint(g.get("tint"))))
    if not text:
        return
    left = x + size + 90
    letters, lines = pen.fit(text, pen.w - PAD - left, room, 50)
    pen.lines(left, y + size / 2 - len(lines) * letters * 0.61, lines, letters)
    if p > 0.15:  # the callout points from the words to the thing
        reach = min(1.0, p)
        pen.arrow((left - 14, y + size / 2), (left - 14 - 62 * reach, y + size / 2), INK, 7, 20)


def placed(items: list[dict[str, Any]]) -> bool:
    return all(i.get("lat") or i.get("lon") for i in items)


def _spots(items: list[dict[str, Any]], x: float, y: float, w: float, h: float) -> list[tuple[float, float]]:
    """Stops by their coordinates with true proportions, or evenly spaced when a coordinate is not proven."""
    if not placed(items):
        n = len(items)
        return [(x + w * (k + 0.5) / n, y + h * (0.32 if k % 2 else 0.62)) for k in range(n)]
    shrink = math.cos(math.radians(sum(float(i["lat"]) for i in items) / len(items)))
    raw = [(float(i["lon"]) * shrink, -float(i["lat"])) for i in items]
    x0, y0 = min(a for a, _ in raw), min(b for _, b in raw)
    dx, dy = max(a for a, _ in raw) - x0, max(b for _, b in raw) - y0
    k = min(w / dx if dx else math.inf, h / dy if dy else math.inf)
    if k == math.inf:
        raise ValueError("усі зупинки мають одні координати")
    return [(x + (w - dx * k) / 2 + (a - x0) * k, y + (h - dy * k) / 2 + (b - y0) * k) for a, b in raw]


def draw_route(pen: Pen, g: dict[str, Any], top: float, p: float) -> None:
    items, colour = g["items"], tint(g.get("tint"))
    real = placed(items)
    room = pen.h - top - PAD
    pad = 70 if real else 0
    if real:
        for k in range(1, 6):  # an empty grid: nothing between the stops is known, so nothing is drawn there
            pen.path([(PAD + (pen.w - 2 * PAD) * k / 6, top), (PAD + (pen.w - 2 * PAD) * k / 6, top + room)], "#2a2a31", 2)
            pen.path([(PAD, top + room * k / 6), (pen.w - PAD, top + room * k / 6)], "#2a2a31", 2)
        pen.arrow((pen.w - PAD - 20, top + 74), (pen.w - PAD - 20, top + 10), SOFT, 4, 16)
        pen.text(pen.w - PAD - 20, top + 94, "N", 26, SOFT, True, "mm")
    spots = _spots(items, PAD + pad * 1.6, top + pad, pen.w - 2 * PAD - 3.2 * pad, room - 2 * pad)
    pen.path(spots, FAINT, 10)
    walk = min(1.0, max(0.0, p)) * (len(spots) - 1)
    done = [*spots[: int(walk) + 1]]
    if int(walk) < len(spots) - 1:
        a, b, t = spots[int(walk)], spots[int(walk) + 1], walk % 1
        done.append((a[0] + (b[0] - a[0]) * t, a[1] + (b[1] - a[1]) * t))
    if len(done) > 1:
        pen.path(done, colour, 10)
    slot = (pen.w - 2 * PAD) / len(items) * (1.7 if not real else 1.2) - 12
    for k, (i, (x, y)) in enumerate(zip(items, spots, strict=True)):
        pen.dot(x, y, 17, INK, SURFACE, 5)
        pen.dot(x, y, 9, colour)
        half = min(slot, 2 * min(x - 14, pen.w - 14 - x))
        size, lines = pen.fit(str(i["label"]), half, 96, 34, smallest=22, most=3)
        value = str(i.get("value") or "")
        high = len(lines) * size * 1.22 + (34 if value else 0)
        near = [spots[j] for j in (k - 1, k + 1) if 0 <= j < len(spots)]
        out_x, out_y = x - sum(a for a, _ in near) / len(near), y - sum(b for _, b in near) / len(near)
        up, side = out_y <= 0, 1 if out_x > 0 else -1  # away from the lines that meet here
        at = y - 30 - high if up else y + 30
        at = pen.lines(x, at, lines, size, INK, False, True, 5)
        if value:
            pen.lines(x, at, [value], 28, SOFT, True, True, 5)
        if i.get("mark"):
            if len(near) == 2 and abs(out_x) < abs(out_y):  # between the two lines
                pen.arrow((x, y + (92 if up else -92)), (x, y + (26 if up else -26)), INK, 7, 20)
                continue
            pen.arrow((x + side * 84, y + (30 if up else -30)), (x + side * 24, y + (6 if up else -6)), INK, 7, 20)
