"""Generate Frankenstein Content Factory app icons and favicon from master SVG geometry.

Usage:
    adapters/ingestion/footage_scout/.venv/Scripts/python.exe scripts/gen_app_icons.py
"""

from __future__ import annotations

import io
import math
import struct
from pathlib import Path

from PIL import Image, ImageDraw

ROOT = Path(__file__).resolve().parent.parent
TAURI_ICONS = ROOT / "desktop" / "src-tauri" / "icons"
WEB_DIR = ROOT / "internal" / "server" / "web"

# Master SVG geometry in 32x32 viewBox (matches internal/server/web/mark.svg).
BADGE_COLOR = (255, 0, 51, 255)  # #FF0033
FG_COLOR = (255, 255, 255, 255)  # #FFFFFF
BADGE_BOX = (0.0, 3.0, 32.0, 29.0)  # x=0, y=3, w=32, h=26
BADGE_RADIUS = 7.5
PLAY_TRI = [(6.8, 9.2), (15.6, 16.0), (6.8, 22.8)]
CHEVRON_PTS = [(19.2, 10.2), (24.8, 16.0), (19.2, 21.8)]
CHEVRON_WIDTH = 2.5
MASTER_SIZE = 1024  # 32x supersampling over 32x32 viewBox
VIEWBOX = 32.0


def _draw_round_polyline(
    draw: ImageDraw.ImageDraw, pts: list[tuple[float, float]], width: float, fill: tuple[int, int, int, int]
) -> None:
    """Draw a polyline with exact SVG stroke-linecap='round' and stroke-linejoin='round'."""
    half = width / 2.0
    for (x0, y0), (x1, y1) in zip(pts, pts[1:]):
        dx, dy = x1 - x0, y1 - y0
        length = math.hypot(dx, dy)
        if length == 0.0:
            continue
        nx, ny = -dy / length * half, dx / length * half
        draw.polygon([(x0 + nx, y0 + ny), (x1 + nx, y1 + ny), (x1 - nx, y1 - ny), (x0 - nx, y0 - ny)], fill=fill)
    for x, y in pts:
        draw.ellipse((x - half, y - half, x + half, y + half), fill=fill)


def render_master(size: int = MASTER_SIZE) -> Image.Image:
    """Render the master RGBA icon at `size x size` using center-aligned coordinates."""
    scale = size / VIEWBOX
    pt = lambda x, y: (x * scale - 0.5, y * scale - 0.5)
    img = Image.new("RGBA", (size, size), (0, 0, 0, 0))
    draw = ImageDraw.Draw(img)
    x0, y0 = pt(BADGE_BOX[0], BADGE_BOX[1])
    x1, y1 = pt(BADGE_BOX[2], BADGE_BOX[3])
    draw.rounded_rectangle((x0, y0, x1, y1), radius=BADGE_RADIUS * scale, fill=BADGE_COLOR)
    draw.polygon([pt(x, y) for x, y in PLAY_TRI], fill=FG_COLOR)
    _draw_round_polyline(draw, [pt(x, y) for x, y in CHEVRON_PTS], CHEVRON_WIDTH * scale, FG_COLOR)
    return img


def downsample(master: Image.Image, size: int) -> Image.Image:
    return master.resize((size, size), Image.Resampling.LANCZOS)


def png_bytes(img: Image.Image) -> bytes:
    buf = io.BytesIO()
    img.save(buf, format="PNG", optimize=True)
    return buf.getvalue()


def save_ico(path: Path, frames: list[Image.Image]) -> None:
    """Pack RGBA images as PNG-in-ICO frames (Vista+, Tauri, and modern browsers)."""
    payloads = [png_bytes(im) for im in frames]
    header = struct.pack("<HHH", 0, 1, len(frames))
    offset = 6 + 16 * len(frames)
    entries = bytearray()
    for im, data in zip(frames, payloads):
        w, h = im.size
        if w > 256 or h > 256:
            raise ValueError(f"ICO frame exceeds 256px: {(w, h)}")
        entries.extend(struct.pack("<BBBBHHII", 0 if w == 256 else w, 0 if h == 256 else h, 0, 0, 0, 32, len(data), offset))
        offset += len(data)
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_bytes(header + bytes(entries) + b"".join(payloads))


def verify_ico(path: Path, expected_sizes: list[tuple[int, int]]) -> None:
    raw = path.read_bytes()
    reserved, img_type, count = struct.unpack_from("<HHH", raw, 0)
    if reserved != 0 or img_type != 1 or count != len(expected_sizes):
        raise AssertionError(f"{path}: bad ICO header {(reserved, img_type, count)}")
    dims = []
    for i in range(count):
        w, h, _p, _r, _pl, bpp, size, off = struct.unpack_from("<BBBBHHII", raw, 6 + 16 * i)
        if bpp != 32 or raw[off : off + 8] != b"\x89PNG\r\n\x1a\n" or off + size > len(raw):
            raise AssertionError(f"{path}: invalid PNG frame #{i}")
        dims.append((w or 256, h or 256))
    if dims != expected_sizes:
        raise AssertionError(f"{path}: expected {expected_sizes}, got {dims}")


def verify_tiny_image(img: Image.Image, label: str) -> str:
    """Ensure zero dark-blue pixels and a distinct red gap between triangle and chevron."""
    w, h = img.size
    pixels = img.load()
    dark_blue = sum(
        1
        for y in range(h)
        for x in range(w)
        if (px := pixels[x, y])[3] > 32 and px[2] > px[0] + 20 and px[2] > px[1] + 10
    )
    if dark_blue:
        raise AssertionError(f"{label}: found {dark_blue} dark-blue pixels")
    mid_y = h // 2
    strip = "".join(
        "W" if a > 128 and g > 140 and b > 140 else "R" if a > 128 and r > 180 and g < 100 else "."
        for r, g, b, a in (pixels[x, mid_y] for x in range(w))
    )
    if len([s for s in strip.split("R") if "W" in s]) < 2:
        raise AssertionError(f"{label}: triangle/chevron merged on row {mid_y}: {strip}")
    return strip


def main() -> None:
    master = render_master(MASTER_SIZE)
    TAURI_ICONS.mkdir(parents=True, exist_ok=True)
    WEB_DIR.mkdir(parents=True, exist_ok=True)
    for path, size in [
        (TAURI_ICONS / "icon.png", 512),
        (TAURI_ICONS / "128x128@2x.png", 256),
        (TAURI_ICONS / "128x128.png", 128),
        (TAURI_ICONS / "32x32.png", 32),
    ]:
        path.write_bytes(png_bytes(downsample(master, size)))
        print(f"wrote {path.relative_to(ROOT)} ({size}x{size}, {path.stat().st_size} bytes)")
    ico_sizes = [16, 24, 32, 48, 64, 128, 256]
    ico_frames = {s: downsample(master, s) for s in ico_sizes}
    app_ico = TAURI_ICONS / "icon.ico"
    save_ico(app_ico, [ico_frames[s] for s in ico_sizes])
    verify_ico(app_ico, [(s, s) for s in ico_sizes])
    print(f"wrote {app_ico.relative_to(ROOT)} ({len(ico_sizes)} frames, {app_ico.stat().st_size} bytes)")
    fav_sizes = [16, 32, 48]
    fav_ico = WEB_DIR / "favicon.ico"
    save_ico(fav_ico, [ico_frames[s] for s in fav_sizes])
    verify_ico(fav_ico, [(s, s) for s in fav_sizes])
    print(f"wrote {fav_ico.relative_to(ROOT)} ({len(fav_sizes)} frames, {fav_ico.stat().st_size} bytes)")
    for s in (16, 24, 32):
        print(f"mid-row {s}x{s}: {verify_tiny_image(ico_frames[s], f'{s}x{s}')}")


if __name__ == "__main__":
    main()
