"""Pictures of the pilot that no sign and no free photograph has: drawn here from plain geometry for the exact words.

A drawing shows what the line says and nothing else. It is still a stand-in: a real video takes footage or an own picture.
"""

import math
import random

from PIL import Image, ImageDraw, ImageFilter, ImageFont

FONT = "C:/Windows/Fonts/georgiab.ttf"
W, H = 1296, 2304
RAINBOW = ("#e5322d", "#f28c1e", "#f4d51f", "#3aa655", "#2f7de1", "#6b3fa0")


def ground(top: str, low: str) -> Image.Image:
    """A quiet background from one colour to another."""
    line = Image.linear_gradient("L").resize((W, H))
    return Image.composite(Image.new("RGB", (W, H), low), Image.new("RGB", (W, H), top), line)


def shadow(img: Image.Image, mask: Image.Image, dx: int = 24, dy: int = 40, blur: int = 26) -> None:
    dark = Image.new("L", (W, H))
    dark.paste(mask.point(lambda a: a * 130 // 255), (dx, dy))
    img.paste((0, 0, 0), (0, 0), dark.filter(ImageFilter.GaussianBlur(blur)))


def letters(rand: random.Random) -> Image.Image:
    """Metal letters of a printer: mirrored, raised, in a wooden frame, one of them taken out."""
    img = ground("#5b3d24", "#33200f")
    d = ImageDraw.Draw(img)
    for y in range(0, H, 46):
        d.line((0, y, W, y + rand.randint(-14, 14)), fill="#4a301b", width=rand.randint(3, 9))
    rows, side = ("ДРУК", "АРКУ", "ШІСТ"), 212  # the case ends above the line of subtitles
    d.rounded_rectangle((180, 610, 1116, 1450), 26, fill="#7a5533", outline="#2a190b", width=16)
    for r, row in enumerate(rows):
        for c, letter in enumerate(row):
            x, y = 224 + c * side, 660 + r * (side + 40)
            if (r, c) == (1, 2):  # the free place shows that the letters move
                d.rectangle((x, y, x + side - 20, y + side + 16), fill="#24160a")
                continue
            block(img, x, y, side - 20, side + 16, letter)
    lone = Image.new("RGBA", (W, H))
    block(lone, 560, 236, 250, 290, "К")
    lone = lone.rotate(-14, Image.BICUBIC, center=(685, 380))
    shadow(img, lone.getchannel("A"), 34, 60)
    img.paste(lone, (0, 0), lone)
    return img


def block(img: Image.Image, x: int, y: int, w: int, h: int, letter: str) -> None:
    d = ImageDraw.Draw(img)
    d.rounded_rectangle((x, y, x + w, y + h), 14, fill="#8d949b", outline="#3d4247", width=6)
    d.rounded_rectangle((x + 16, y + 14, x + w - 16, y + h - 18), 10, fill="#b7bec5")
    sign = Image.new("L", (w, h))
    ImageDraw.Draw(sign).text((w / 2, h / 2), letter, font=ImageFont.truetype(FONT, 165), fill=255, anchor="mm")
    sign = sign.transpose(Image.FLIP_LEFT_RIGHT)  # a printing letter is a mirror of the printed one
    img.paste("#e9edf0", (x - 4, y - 5), sign)
    img.paste("#23272b", (x, y), sign)


def tower(rand: random.Random) -> Image.Image:
    """A stone clock tower over the roofs of a town."""
    img = ground("#86b4dc", "#f0dcb8")
    d = ImageDraw.Draw(img)
    for n in range(7):
        x, top = -60 + n * 210, 1880 + rand.randint(-80, 70)
        d.rectangle((x, top, x + 200, H), fill=("#a8785a", "#b98f6a", "#94664b")[n % 3])
        d.polygon(((x - 14, top), (x + 100, top - 130), (x + 214, top)), fill="#7c3f2e")
        for w in (40, 120):
            d.rectangle((x + w, top + 70, x + w + 44, top + 140), fill="#f6d58a")
    d.rectangle((388, 700, 908, 2250), fill="#c9b794")
    for r in range(26):
        y = 700 + r * 60
        d.line((388, y, 908, y), fill="#ab9a78", width=5)
        for x in range(388 + (r % 2) * 65, 908, 130):
            d.line((x, y, x, y + 60), fill="#ab9a78", width=5)
    d.rectangle((348, 640, 948, 712), fill="#a8977a")
    d.polygon(((348, 640), (648, 190), (948, 640)), fill="#5d3a33")
    d.line((648, 60, 648, 200), fill="#3b2a26", width=12)
    d.ellipse((626, 40, 670, 84), fill="#d8a93a")
    cx, cy, r = 648, 1000, 238
    d.ellipse((cx - r - 26, cy - r - 26, cx + r + 26, cy + r + 26), fill="#5a4a38")
    d.ellipse((cx - r, cy - r, cx + r, cy + r), fill="#fbf4e2")
    marks = ("XII", "I", "II", "III", "IV", "V", "VI", "VII", "VIII", "IX", "X", "XI")
    for n, m in enumerate(marks):
        a = math.radians(n * 30 - 90)
        d.text((cx + math.cos(a) * 192, cy + math.sin(a) * 192), m, font=ImageFont.truetype(FONT, 50), fill="#2b2119", anchor="mm")
    for turn, length, wide in ((305, 112, 20), (60, 168, 12)):
        a = math.radians(turn - 90)
        d.line((cx, cy, cx + math.cos(a) * length, cy + math.sin(a) * length), fill="#1d1712", width=wide)
    d.ellipse((cx - 18, cy - 18, cx + 18, cy + 18), fill="#1d1712")
    d.pieslice((558, 1500, 738, 1700), 180, 360, fill="#3f3226")
    d.rectangle((558, 1600, 738, 1820), fill="#3f3226")
    return img


def kernel(d: ImageDraw.ImageDraw, x: float, y: float, size: float) -> None:
    d.ellipse((x - size * 0.8, y - size, x + size * 0.8, y + size * 0.9), fill="#e9a21c", outline="#a8650c", width=5)
    d.polygon(((x - size * 0.3, y + size * 0.7), (x, y + size * 1.35), (x + size * 0.3, y + size * 0.7)), fill="#f7e2ae")
    d.ellipse((x - size * 0.4, y - size * 0.7, x - size * 0.05, y - size * 0.1), fill="#f9d470")


def puff(img: Image.Image, x: float, y: float, size: float, rand: random.Random) -> None:
    """An open kernel: white lobes around the rest of the golden shell."""
    layer = Image.new("RGBA", (W, H))
    d = ImageDraw.Draw(layer)
    for n in range(9):
        a, r = n * 2.4, size * (0.35 + 0.5 * rand.random())
        px, py, s = x + math.cos(a) * r, y + math.sin(a) * r, size * (0.5 + 0.2 * rand.random())
        d.ellipse((px - s, py - s, px + s, py + s), fill="#fffaf0", outline="#e3d3b0", width=max(3, round(size / 40)))
    for n in range(9):
        a, r, s = n * 2.4 + 1, size * 0.45, size * 0.42
        d.ellipse((x + math.cos(a) * r - s, y + math.sin(a) * r - s, x + math.cos(a) * r + s, y + math.sin(a) * r + s), fill="#fffdf7")
    d.pieslice((x - size * 0.42, y - size * 0.3, x + size * 0.42, y + size * 0.6), 20, 160, fill="#d98d17")
    shadow(img, layer.getchannel("A"))
    img.paste(layer, (0, 0), layer)


def pan(rand: random.Random, quiet: bool = False) -> Image.Image:
    """Golden kernels in a hot pan. One jumps out, unless nothing has happened yet."""
    img = ground("#46525c", "#22282d")
    d = ImageDraw.Draw(img)
    d.rounded_rectangle((590, 1640, 710, 2304), 50, fill="#8a4b22")
    d.ellipse((140, 760, 1160, 1780), fill="#15181b", outline="#59636b", width=26)
    d.ellipse((220, 840, 1080, 1700), fill="#2b3136")
    for _ in range(46):
        a, r = rand.random() * 6.283, 350 * math.sqrt(rand.random())
        kernel(d, 650 + math.cos(a) * r, 1270 + math.sin(a) * r, 44)
    if quiet:
        return img
    for x, y in ((520, 640), (560, 720), (610, 810)):
        d.arc((x - 40, y - 40, x + 40, y + 40), 200, 320, fill="#c7d0d6", width=8)
    kernel(d, 640, 520, 88)
    puff(img, 880, 420, 150, rand)
    return img


def cut_kernel(step: int, rand: random.Random) -> Image.Image:
    """A kernel cut in half: 1 a drop of water inside, 2 the drop turns to steam over a fire, 3 the steam presses on the
    shell, 4 the shell breaks."""
    img = ground("#c98d4f", "#7d4f26")
    d = ImageDraw.Draw(img)
    for y in range(0, H, 190):  # whole kernels on a wooden table around the cut one
        d.line((0, y, W, y + rand.randint(-20, 20)), fill="#6b4320", width=7)
    for _ in range(26):
        kernel(d, rand.randint(40, W - 40), rand.randint(80, H - 80), rand.randint(52, 80))
    cx, cy = 648, 1010
    d.polygon(((cx - 130, cy + 420), (cx, cy + 640), (cx + 130, cy + 420)), fill="#f3dca2", outline="#9a5b0d", width=16)
    d.ellipse((cx - 400, cy - 490, cx + 400, cy + 490), fill="#e39a18", outline="#8c4f08", width=26)
    d.ellipse((cx - 330, cy - 420, cx + 330, cy + 420), fill="#fff1cd")
    if step == 1:
        d.polygon(((cx, cy - 260), (cx - 140, cy + 40), (cx + 140, cy + 40)), fill="#2f8fe0")
        d.ellipse((cx - 156, cy - 70, cx + 156, cy + 220), fill="#2f8fe0")
        d.arc((cx - 100, cy - 10, cx + 60, cy + 170), 110, 190, fill="#d5edff", width=18)
        return img
    for n in range(26 if step == 2 else 60):
        a, r = rand.random() * 6.283, 270 * math.sqrt(rand.random())
        x, y, s = cx + math.cos(a) * r, cy + math.sin(a) * r * 1.2, rand.randint(24, 46)
        d.ellipse((x - s, y - s, x + s, y + s), fill="#dcebf5", outline="#8fb4cc", width=5)
    if step == 2:
        for n in range(9):
            x, high = 140 + n * 128, rand.randint(230, 420)
            d.polygon(((x - 90, 2130), (x - 40, 2130 - high * 0.6), (x, 2130 - high), (x + 50, 2130 - high * 0.55), (x + 90, 2130)), fill="#ef6a1f")
            d.polygon(((x - 45, 2130), (x, 2130 - high * 0.6), (x + 45, 2130)), fill="#ffd257")
    for n in range(8 if step > 2 else 0):
        a = n * math.pi / 4 + 0.39
        near, far = (300, 385) if step == 3 else (430, 620)
        ray(d, [(cx + math.cos(a) * (near - 150), cy + math.sin(a) * (near - 150) * 1.2), (cx + math.cos(a) * far * 0.9, cy + math.sin(a) * far)], "#e5322d" if step == 3 else "#f2f8fc", 30)
    if step == 4:
        for turn in (0.2, 1.2, 2.5, 3.6, 4.9, 5.6):
            way = [(cx + math.cos(turn + (k % 2) * 0.09) * (250 + k * 50), cy + math.sin(turn + (k % 2) * 0.09) * (250 + k * 50) * 1.2) for k in range(5)]
            d.line(way, fill="#2a1804", width=22)
    return img


def popcorn(rand: random.Random) -> Image.Image:
    """The soft inside swells and stays a white cloud: a heap of open kernels, a few hard ones among them."""
    img = ground("#b9532f", "#7c2c19")
    for y in range(520, 2500, 230):
        for x in range(-40, W + 160, 230):
            puff(img, x + rand.randint(-60, 60), y + rand.randint(-50, 50), 130, rand)
    puff(img, 640, 1190, 300, rand)
    d = ImageDraw.Draw(img)
    for x, y in ((250, 1690), (1010, 1730), (560, 1900), (820, 2140), (330, 2180)):
        kernel(d, x, y, 60)
    return img


def ray(d: ImageDraw.ImageDraw, points: list, colour: str, wide: int, arrow: bool = True) -> None:
    d.line(points, fill=colour, width=wide, joint="curve")
    (x0, y0), (x1, y1) = points[-2:]
    a = math.atan2(y1 - y0, x1 - x0)
    if arrow:
        d.polygon([(x1 + math.cos(a + t) * s, y1 + math.sin(a + t) * s) for t, s in ((0, wide * 2.2), (2.3, wide * 2), (-2.3, wide * 2))], fill=colour)


def trace(n: float, turn: float, impact: float) -> list:
    """The real way of a ray in a round drop of radius 1: the points where it enters, comes back and leaves, and the
    angle it leaves at. Angles are in radians, down is positive as in a picture."""

    def bend(ray: float, normal: float, ratio: float) -> float:
        return normal + math.asin(math.sin(ray - normal) * ratio)

    first = turn + math.pi + math.asin(impact)
    inside = bend(turn, first + math.pi, 1 / n)
    half = inside - (first + math.pi)
    back = first + math.pi + 2 * half
    leave = back + math.pi + 2 * half
    return [(math.cos(a), math.sin(a)) for a in (first, back, leave)] + [bend(leave - half, leave, n)]


def drop(step: int) -> Image.Image:
    """The way of one ray through a round drop: 1 it bends, 2 it comes back, 3 it splits, 4 every colour has its angle.
    The glass of the drawing separates the colours more than water does, otherwise nobody would see it."""
    img = ground("#1d3a5c", "#0d1a2c")
    cx, cy, r = 740, 1010, 430
    glass = Image.new("L", (W, H))
    ImageDraw.Draw(glass).ellipse((cx - r, cy - r, cx + r, cy + r), fill=105)
    img.paste("#8fd0f5", (0, 0), glass)
    d = ImageDraw.Draw(img)
    d.ellipse((cx - r, cy - r, cx + r, cy + r), outline="#d8f1ff", width=14)
    turn, impact = math.radians(14), 0.8
    at = [(cx + x * r, cy + y * r) for x, y in trace(1.333, turn, impact)[:3]]
    far = (at[0][0] - math.cos(turn) * 440, at[0][1] - math.sin(turn) * 440)
    d.ellipse((far[0] - 170, far[1] - 170, far[0] + 170, far[1] + 170), fill="#ffd84a")
    ray(d, [far, at[0]], "#fff3b0", 28, False)
    ray(d, at[:2], "#fff3b0", 22, step == 1)
    if step == 1:
        for n in range(5):  # where it would go without the bend
            p = [(at[0][0] + math.cos(turn) * s, at[0][1] + math.sin(turn) * s) for s in (30 + n * 110, 90 + n * 110)]
            d.line(p, fill="#b9dcf0", width=9)
    if step == 2:
        ray(d, at[1:], "#fff3b0", 22)
        d.ellipse((at[1][0] - 26, at[1][1] - 26, at[1][0] + 26, at[1][1] + 26), fill="#ffffff")
    if step > 2:
        colours = [(c, 1.30 + k * 0.022) for k, c in enumerate(RAINBOW)]
        for colour, n in colours if step == 3 else (colours[0], colours[4]):
            *way, angle = trace(n, turn, impact)
            back, out = ((cx + x * r, cy + y * r) for x, y in way[1:])
            d.line((back, out), fill=colour, width=10)
            ray(d, [out, (out[0] + math.cos(angle) * 560, out[1] + math.sin(angle) * 560)], colour, 24 if step == 3 else 38, step == 4)
    return img


def iceberg(rand: random.Random) -> Image.Image:
    """A small part over the sea, the most of the ice under it."""
    img = ground("#bcd9ea", "#0b3d63")
    d = ImageDraw.Draw(img)
    line = 820
    d.rectangle((0, line, W, H), fill="#1f6f9f")
    for y in range(line, H, 12):
        k = (y - line) / (H - line)
        d.rectangle((0, y, W, y + 12), fill=(round(31 - 20 * k), round(111 - 72 * k), round(159 - 90 * k)))
    d.polygon(((430, line), (520, 640), (640, 500), (720, 600), (800, 560), (900, line)), fill="#ffffff")
    d.polygon(((640, 500), (720, 600), (760, line), (610, line)), fill="#d5e8f3")
    under = ((360, line), (960, line), (1090, 1080), (1010, 1420), (820, 1760), (660, 1930), (470, 1640), (260, 1330), (250, 1040))
    d.polygon(under, fill="#8cc4e2")
    d.polygon(((360, line), (620, line), (560, 1200), (660, 1930), (470, 1640), (260, 1330), (250, 1040)), fill="#a9d6ec")
    for _ in range(60):
        x, y = rand.randint(0, W), rand.randint(line + 40, H)
        d.ellipse((x, y, x + 12, y + 12), outline="#7db7d6", width=3)
    d.line([(x, line + 9 * math.sin(x / 45)) for x in range(0, W + 20, 20)], fill="#e6f5fb", width=12)
    return img


def glass(rand: random.Random) -> Image.Image:
    """Ice cubes that float at the top of a glass of water."""
    img = ground("#d9c7a8", "#8e6c45")
    d = ImageDraw.Draw(img)
    d.rectangle((0, 1900, W, H), fill="#6c4a2b")
    d.polygon(((270, 560), (1026, 560), (930, 2010), (366, 2010)), fill="#dcebf0", outline="#ffffff", width=14)
    d.polygon(((292, 800), (1004, 800), (922, 1980), (374, 1980)), fill="#7fc0dd")
    for x, y, turn in ((430, 800, 12), (650, 770, -9), (850, 830, 21), (560, 1000, -24), (770, 1020, 8)):
        cube = Image.new("RGBA", (260, 260))
        c = ImageDraw.Draw(cube)
        c.rounded_rectangle((30, 30, 230, 230), 34, fill=(236, 248, 253, 235), outline=(255, 255, 255, 255), width=8)
        c.line((60, 90, 130, 60), fill=(255, 255, 255, 255), width=12)
        c.polygon(((150, 220), (220, 150), (220, 220)), fill=(178, 218, 236, 255))
        cube = cube.rotate(turn, Image.BICUBIC)
        img.paste(cube, (x - 130, y - 130), cube)
    for _ in range(24):
        x, y = rand.randint(420, 880), rand.randint(1180, 1900)
        d.ellipse((x, y, x + 16, y + 16), outline="#d8f0fa", width=4)
    return img


def frozen(rand: random.Random) -> Image.Image:
    """The same water in two glasses: the frozen one takes more room and has cracked its glass."""
    img = ground("#dfe7ea", "#9fb0b8")
    d = ImageDraw.Draw(img)
    d.rectangle((0, 1800, W, H), fill="#7a5a3c")
    for y in range(1840, H, 90):
        d.line((0, y, W, y + rand.randint(-12, 12)), fill="#694b30", width=6)
    for x, top, colour in ((206, 1120, "#4fa3d1"), (672, 900, "#cfeaf6")):
        d.rectangle((x, 700, x + 416, 1860), fill="#eef6f9", outline="#ffffff", width=16)
        d.rectangle((x + 20, top, x + 396, 1840), fill=colour)
        for _ in range(26):
            px, py = rand.randint(x + 60, x + 320), rand.randint(top + 30, 1760)
            if x < 500:
                d.arc((px, py, px + 70, py + 24), 190, 350, fill="#8fcbe8", width=5)
            else:
                d.line((px, py, px + rand.randint(-60, 60), py + rand.randint(-70, 70)), fill="#ffffff", width=8)
    d.polygon(((692, 900), (770, 850), (880, 880), (980, 840), (1068, 900)), fill="#e4f4fb")
    d.line(((1080, 960), (1020, 1090), (1086, 1200), (1000, 1330), (1078, 1480)), fill="#34434b", width=14)
    return img


def mirror() -> Image.Image:
    """White light comes to a mirror and leaves it white."""
    img = ground("#33414b", "#1b232a")
    d = ImageDraw.Draw(img)
    d.rounded_rectangle((820, 420, 1010, 1900), 40, fill="#7b5a34", outline="#3c2915", width=12)
    d.rounded_rectangle((790, 470, 880, 1850), 24, fill="#cfe6ee", outline="#f4fbfd", width=10)
    for y in range(560, 1800, 150):
        d.line((806, y + 60, 864, y), fill="#ffffff", width=8)
    ray(d, [(60, 520), (770, 1130)], "#ffffff", 44)
    ray(d, [(770, 1190), (130, 1760)], "#ffffff", 44)
    return img


def draw(name: str, seed: int) -> Image.Image:
    rand = random.Random(seed)
    if name.startswith("drop"):
        return drop(int(name[4:]))
    if name.startswith("kernel"):
        return cut_kernel(int(name[6:]), rand)
    if name == "pan_quiet":
        return pan(rand, quiet=True)
    return {"letters": letters, "tower": tower, "pan": pan, "popcorn": popcorn, "iceberg": iceberg, "glass": glass, "frozen": frozen}[name](rand) if name != "mirror" else mirror()
