"""A drawing surface shared by all graphics: one type scale, one set of inks, marks and corners.

Everything is drawn twice as large and reduced once, so the edges stay smooth without a vector library.
"""

from __future__ import annotations

from pathlib import Path

from PIL import Image, ImageDraw, ImageFont

SCALE = 2
INK, SOFT, FAINT = "#f7f7f8", "#c3c3cb", "#5f5f6b"
SURFACE, EDGE = "#1c1c21", "#3a3a43"
TINTS = {"blue": "#4a90ec", "teal": "#1fb8a6", "green": "#35b35c", "amber": "#e8a317", "red": "#ec5f57", "violet": "#9b82f3"}
MIN_TEXT = 26  # smaller words cannot be read on a phone


class Unreadable(ValueError):
    """The data does not fit the space: an honest refusal instead of tiny or cut words."""


def tint(name: object) -> str:
    return TINTS.get(str(name), TINTS["blue"])


class Pen:
    def __init__(self, width: int, height: int, fonts: Path) -> None:
        self.w, self.h, self.fonts = width, height, fonts
        self.img = Image.new("RGBA", (width * SCALE, height * SCALE), (0, 0, 0, 0))
        self.draw = ImageDraw.Draw(self.img)
        self._fonts: dict[tuple[str, int], ImageFont.FreeTypeFont] = {}

    def font(self, size: int, heavy: bool = False) -> ImageFont.FreeTypeFont:
        key = ("Montserrat-ExtraBold.ttf" if heavy else "Montserrat-Bold.ttf", size)
        if key not in self._fonts:
            try:
                self._fonts[key] = ImageFont.truetype(str(self.fonts / key[0]), size * SCALE)
            except OSError as exc:
                raise ValueError(f"немає шрифту {key[0]} для схеми") from exc
        return self._fonts[key]

    def width(self, text: str, size: int, heavy: bool = False) -> float:
        return self.font(size, heavy).getlength(text) / SCALE

    def wrap(self, text: str, size: int, room: float, heavy: bool = False) -> list[str]:
        lines, line = [], ""
        for word in text.split():
            trial = f"{line} {word}".strip()
            if line and self.width(trial, size, heavy) > room:
                lines.append(line)
                line = word
            else:
                line = trial
        return [*lines, line] if line else lines

    def fit(self, text: str, room: float, height: float, largest: int, heavy: bool = False, smallest: int = MIN_TEXT,
            most: int = 6) -> tuple[int, list[str]]:
        """The largest size at which the whole text fits. Nothing is ever cut with an ellipsis."""
        for size in range(largest, smallest - 1, -2):
            lines = self.wrap(text, size, room, heavy)
            if len(lines) <= most and len(lines) * size * 1.22 <= height and all(self.width(x, size, heavy) <= room for x in lines):
                return size, lines
        raise Unreadable(f"текст не вміщується у графіку: «{text[:40]}»")

    def text(self, x: float, y: float, text: str, size: int, colour: str = INK, heavy: bool = False, anchor: str = "lm",
             halo: int = 0) -> None:
        self.draw.text((x * SCALE, y * SCALE), text, font=self.font(size, heavy), fill=colour, anchor=anchor, stroke_width=halo * SCALE,
                       stroke_fill=SURFACE)

    def lines(self, x: float, y: float, lines: list[str], size: int, colour: str = INK, heavy: bool = False, centre: bool = False,
              halo: int = 0) -> float:
        """Draws lines down from y and returns the next free y."""
        for line in lines:
            y += size * 0.61
            self.text(x, y, line, size, colour, heavy, "mm" if centre else "lm", halo)
            y += size * 0.61
        return y

    def box(self, x: float, y: float, w: float, h: float, fill: str | None, r: float = 0, edge: str | None = None, line: float = 2) -> None:
        if w > 0 and h > 0:
            self.draw.rounded_rectangle((x * SCALE, y * SCALE, (x + w) * SCALE, (y + h) * SCALE), min(r, w / 2, h / 2) * SCALE, fill,
                                        edge, round(line * SCALE) if edge else 0)

    def bar(self, x: float, y: float, w: float, h: float, fill: str) -> None:
        """A bar from the zero line: square at the base, rounded at the data end."""
        self.box(x, y, w, h, fill, 6)
        self.box(x, y, min(w / 2, 8), h, fill)

    def dot(self, x: float, y: float, r: float, fill: str | None, edge: str | None = None, line: float = 4) -> None:
        self.draw.ellipse([v * SCALE for v in (x - r, y - r, x + r, y + r)], fill, edge, round(line * SCALE) if edge else 0)

    def path(self, points: list[tuple[float, float]], colour: str, line: float = 6) -> None:
        self.draw.line([(x * SCALE, y * SCALE) for x, y in points], colour, round(line * SCALE), joint="curve")
        for x, y in (points[0], points[-1]):
            self.dot(x, y, line / 2, colour)

    def poly(self, points: list[tuple[float, float]], fill: str) -> None:
        self.draw.polygon([(x * SCALE, y * SCALE) for x, y in points], fill)

    def arrow(self, a: tuple[float, float], b: tuple[float, float], colour: str = INK, line: float = 7, head: float = 22) -> None:
        """An arrow with its tip exactly at b."""
        dx, dy = b[0] - a[0], b[1] - a[1]
        size = max(1.0, (dx * dx + dy * dy) ** 0.5)
        ux, uy = dx / size, dy / size
        base = (b[0] - ux * head, b[1] - uy * head)
        self.path([a, base], colour, line)
        self.poly([b, (base[0] - uy * head * 0.62, base[1] + ux * head * 0.62), (base[0] + uy * head * 0.62, base[1] - ux * head * 0.62)], colour)

    def done(self) -> Image.Image:
        return self.img.resize((self.w, self.h), Image.Resampling.LANCZOS)
