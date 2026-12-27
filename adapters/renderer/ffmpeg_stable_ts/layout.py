"""Where things stand in a 1080 x 1920 frame, so the words, the host and the graphics never share a place.

Subtitles keep their own band. The lowest quarter and the right column belong to the buttons of the platform.
"""

from __future__ import annotations

from dataclasses import dataclass
from typing import Any

from mascot import HOOK_SCALE, PAD, H, W

LEFT, RIGHT = 72, 918  # the right column is covered by the buttons of the app
TOP, UNDER_HOOK = 290, 540
CHIN, EARS = 494, 60  # rows of the drawing that bound the head
CARD = 380  # height every kind of graphic can be read at
BARE = ("host", "scheme", "reaction", "dialogue")
Box = tuple[int, int, int, int]


@dataclass(frozen=True)
class Spot:
    """A character: its width, the centre line, the feet, the mirror and the room for a larger greeting."""

    who: str
    width: int
    centre: float
    feet: float
    flip: bool = False
    grow: float = 1.0

    @property
    def scale(self) -> float:
        return self.width / W

    def box(self) -> Box:
        """The drawn figure at its largest, without the empty edges of the layers."""
        k = self.scale * self.grow
        return (round(self.centre - 262 * k), round(self.feet - (H - 40) * k), round(524 * k), round((H - 40) * k))


def subtitle_top(pos_pct: Any, size: Any) -> int:
    """The first row two lines of subtitles may touch."""
    return round(1920 * (1 - float(pos_pct or 28) / 100)) - round(float(size or 68) * 2.5)


def spots(show: str, side: str, size_pct: Any, words: int, hook: bool, greet: bool = False) -> list[Spot]:
    """The characters of one scene, none when there is no room. words is the first row of the subtitles."""
    pct, flip = float(size_pct or 38), side == "right"
    if show == "corner":
        width = max(216, min(486, round(1080 * pct / 100)))
        half = width * HOOK_SCALE / 2
        return [Spot("a", width, RIGHT - half if flip else 36 + half, words, flip, HOOK_SCALE if greet else 1.0)]
    if show == "scheme":
        room = words - (UNDER_HOOK if hook else TOP) - CARD - 8  # the data comes first, the host takes the rest
        width = min(390, max(240, round(1080 * pct / 100 * 0.88)), int(room * W / (H - 40)))
        if width < 200:
            return []
        return [Spot("a", width, RIGHT - width / 2 if flip else LEFT + width / 2, words, flip)]
    if show == "dialogue":
        width = max(320, min(440, round(1080 * pct / 100 * 1.08)))
        return [Spot("a", width, LEFT + width / 2 - 20, words), Spot("b", width, RIGHT - width / 2 + 20, words, True)]
    wide, chin = (1.5 if show == "reaction" else 1.2) * pct / 38, words - 60
    scale = min(wide, (chin - (UNDER_HOOK if hook else TOP)) / (CHIN - EARS))
    return [Spot("a", round(W * scale), (LEFT + RIGHT) / 2, chin + (H - CHIN) * scale, flip)]


def card(words: int, hook: bool, host: Spot | None) -> Box:
    """The place of a graphic: under the opening line, above the host or above the subtitles."""
    top = UNDER_HOOK if hook else TOP
    bottom = words - 24 if host is None else round(host.feet - (H - 40) * host.scale) - 8
    height = bottom - top
    if host is None and height > 720:  # a lonely card stands in the middle of the free space
        top, height = top + (height - 720) // 2, 720
    return (LEFT, top, RIGHT - LEFT, height)


def covered(face: tuple[float, float, float, float], box: Box) -> float:
    """Share of a face hidden behind the character, both in pixels."""
    x, y, w, h = face
    bx, by, bw, bh = box
    shared = max(0.0, min(x + w, bx + bw) - max(x, bx)) * max(0.0, min(y + h, by + bh) - max(y, by))
    return shared / max(1.0, w * h)


def canvas(spot: Spot) -> tuple[int, int]:
    """Even size of the transparent track: the figure at its largest and the room for hops and tilts."""
    k = spot.scale * max(spot.grow, 1.06)
    return round((W + 2 * PAD) * k / 2) * 2, round((H + 2 * PAD) * k / 2) * 2


def corner(spot: Spot) -> tuple[int, int]:
    """Top-left corner of that track in the frame."""
    cw, ch = canvas(spot)
    return round(spot.centre - cw / 2), round(spot.feet - ch + PAD * spot.scale)
