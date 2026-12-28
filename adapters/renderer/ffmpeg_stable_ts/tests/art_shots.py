"""Flat drawings as an image model would return them, made of the own mascot Bolt. The truth is known, no model is asked."""
from __future__ import annotations

from pathlib import Path

import numpy as np
from PIL import Image, ImageDraw

BOLT = Path(__file__).resolve().parents[4] / "config/mascots/bolt"
GREEN = (24, 214, 60, 255)
EYES = ("closed", "happy", "wide", "sad", "squint")
MOUTHS = ("D", "C", "E")
POSES = ("wave", "point", "cheer", "think", "shrug", "hold")


def scarf() -> Image.Image:
    img = Image.new("RGBA", (640, 760), (0, 0, 0, 0))
    pen = ImageDraw.Draw(img)
    pen.rounded_rectangle((215, 520, 425, 575), 20, fill=(200, 30, 40, 255), outline=(20, 16, 40, 255), width=6)
    pen.rectangle((370, 560, 410, 660), fill=(200, 30, 40, 255), outline=(20, 16, 40, 255), width=6)
    return img


def shot(path: Path, body="idle", eyes="open", mouth="X", *, shift=(0, 0), extra=None, back=GREEN, zoom=1.0, who=BOLT) -> str:
    """One drawing on a plain background, a little moved and with the grain of a model."""
    page = Image.new("RGBA", (640, 760), (0, 0, 0, 0))
    for name in (f"body_{body}", "head", f"eyes_{eyes}", f"mouth_{mouth}"):
        page.alpha_composite(Image.open(who / f"{name}.png").convert("RGBA"))
    if extra is not None:
        page.alpha_composite(extra)
    k = 0.828 * zoom
    page = page.resize((round(640 * k), round(760 * k)), Image.LANCZOS)
    out = Image.new("RGBA", (768, 912), back)
    out.alpha_composite(page, (max(0, (768 - page.width) // 2 + shift[0]), max(0, 900 - page.height - 91 + shift[1])))
    rnd = np.random.default_rng(len(path.name) + sum(shift))
    raw = np.asarray(out.convert("RGB")).astype(float) + rnd.normal(0, 2.5, (912, 768, 3))
    Image.fromarray(np.clip(raw, 0, 255).astype("uint8")).save(path)
    return str(path)


def parts(folder: Path, eyes=EYES, mouths=MOUTHS, poses=POSES, outfit=True, who=BOLT) -> list[dict]:
    out = [{"name": f"eyes_{n}", "kind": "eyes", "path": shot(folder / f"eyes_{n}.png", eyes=n, shift=(i - 2, 2 - i), who=who)} for i, n in enumerate(eyes)]
    out += [{"name": f"mouth_{n}", "kind": "mouth", "path": shot(folder / f"mouth_{n}.png", mouth=n, shift=(2, -3), who=who)} for n in mouths]
    out += [{"name": f"body_{n}", "kind": "body", "path": shot(folder / f"body_{n}.png", n, shift=(-3, 2), who=who)} for n in poses]
    if outfit:
        out.append({"name": "outfit_1", "kind": "outfit", "path": shot(folder / "outfit_1.png", extra=scarf(), shift=(1, 1), who=who)})
    return out
