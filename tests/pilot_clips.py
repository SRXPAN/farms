"""Pictures of the pilot, made on the spot: free test photographs of scikit-image and drawn signs, both with a moving camera.

They are honest stand-ins for footage: the search of real libraries and their licences stay an operator check.
"""

import hashlib
import json
from concurrent.futures import ThreadPoolExecutor
from datetime import UTC, datetime
from pathlib import Path

import pilot_drawn
from PIL import Image, ImageDraw, ImageFilter, ImageFont, ImageOps
from workbench_farm import BASE, database, ffmpeg, insert, stamp

PHOTOS = BASE / "adapters/renderer/ffmpeg_stable_ts/.venv/Lib/site-packages/skimage/data"
SIGNS = Path("C:/Windows/Fonts/seguiemj.ttf")
# Nobody has looked at these pictures: the program must say so and never count them as fitting. A test of the mechanics
# that needs a finished approval says it openly with Model(vouch=True) and proves nothing about the content.
UNSEEN, VOUCHED = "{}", '{"crop": true, "related": true}'
W, H, SEC = 1296, 2304, 9
GROUNDS = ("gravel.png", "grass.png", "brick.png")
TINTS = (((38, 58, 74), (196, 216, 226)), ((70, 52, 32), (232, 214, 186)), ((34, 62, 40), (196, 220, 186)))


def picture(kind: str, seed: int) -> Image.Image:
    if kind.startswith("drawn:"):
        return pilot_drawn.draw(kind[6:], seed)
    if kind.startswith("photo:"):
        img = Image.open(next(PHOTOS.glob(kind[6:] + ".*"))).convert("RGB")
        scale = max(W / img.width, H / img.height)
        img = img.resize((round(img.width * scale) + 1, round(img.height * scale) + 1), Image.LANCZOS)
        x, y = (img.width - W) // 2, (img.height - H) // 2
        return img.crop((x, y, x + W, y + H))
    ground = Image.open(PHOTOS / GROUNDS[seed % len(GROUNDS)]).convert("L").resize((H, H), Image.LANCZOS).crop((0, 0, W, H))
    ground = ground.filter(ImageFilter.GaussianBlur(3))
    dark, light = TINTS[seed % len(TINTS)]
    img = ImageOps.colorize(ground, dark, light)
    font = ImageFont.truetype(str(SIGNS), 860)
    # The empty box of a missing sign once stood for a mirror in two videos, and nobody but a viewer could notice.
    assert drawn(font, kind) != drawn(font, "\U0010ffff"), f"цей Windows не має знака {kind}"
    one = Image.new("RGBA", (1200, 1200))
    ImageDraw.Draw(one).text((600, 600), kind, font=font, embedded_color=True, anchor="mm")
    sign = Image.new("RGBA", (W, H))
    # Several things on the ground: one large sign alone looks like a title card to the picture model.
    for size, turn, x, y in ((980, -8, 640, 1000), (560, 17, 320, 1820), (480, -21, 1010, 1900), (430, 12, 1000, 330)):
        part = one.rotate(turn + seed % 5, Image.BICUBIC).resize((size, size), Image.LANCZOS)
        sign.alpha_composite(part, (x - size // 2, y - size // 2))
    shade = Image.new("RGBA", (W, H), (0, 0, 0, 150))
    shade.putalpha(sign.getchannel("A").point(lambda a: a * 150 // 255))
    img.paste(shade, (26, 40), shade.filter(ImageFilter.GaussianBlur(22)))
    img.paste(sign, (0, 0), sign)
    return img


def drawn(font: ImageFont.FreeTypeFont, sign: str) -> bytes:
    img = Image.new("RGBA", (1200, 1200))
    ImageDraw.Draw(img).text((600, 600), sign, font=font, embedded_color=True, anchor="mm")
    return img.tobytes()


def clip(folder: Path, name: str, kind: str, seed: int) -> dict:
    """A nine-second shot: the camera drifts and comes closer, so no frame repeats another."""
    still, video = folder / f"{name}.png", folder / f"{name}.mp4"
    picture(kind, seed).save(still)
    side = "1" if seed % 2 else "-1"
    move = (
        f"zoompan=z='1.04+0.10*on/270':x='iw/2-iw/zoom/2+{side}*18*sin(on/38)':y='ih/2-ih/zoom/2+16*cos(on/31)'"
        ":d=1:s=1080x1920:fps=30"
    )
    ffmpeg("-loop", 1, "-framerate", 30, "-t", SEC, "-i", still, "-vf", move, "-pix_fmt", "yuv420p", "-c:v", "libx264", "-preset", "ultrafast", "-crf", 18, video)
    thumb = folder / f"{name}.jpg"
    for at, out in ((SEC / 2, thumb), (0.1, folder / f"{name}.first.jpg"), (SEC - 0.2, folder / f"{name}.last.jpg")):
        ffmpeg("-ss", at, "-i", video, "-frames:v", 1, "-vf", "scale=540:-2", out)
    still.unlink()
    return {"file_path": str(video), "thumb_path": str(thumb), "duration_ms": SEC * 1000, "sha256": hashlib.sha256(video.read_bytes()).hexdigest()}


def footage(root: Path, brand: str, topic_id: str, topic: dict, look: str = UNSEEN) -> int:
    """Stores a shot for every scene that asks for a picture, with the owner's permission for exactly these files."""
    folder = root / "data/assets/topics" / topic_id / "shots"
    folder.mkdir(parents=True, exist_ok=True)
    ts = stamp(datetime.now(UTC))

    def make(job: tuple) -> tuple:
        n, picture_ = job
        kind, text = picture_.split("|", 1)
        name = f"{topic['id'].lower()}_{n}"
        made = clip(folder, name, kind, sum(map(ord, topic["id"])) + n)
        tags = [w for w in text.split() if len(w) > 2 and w not in ("the", "and", "with")]
        return name, text, made, [text, *tags]

    with ThreadPoolExecutor(3) as pool:
        rows = list(pool.map(make, [(n, line[4]) for n, line in enumerate(topic["lines"]) if len(line) > 4 and line[4]]))
    with database(root) as db:
        for name, text, made, tags in rows:
            url = f"https://pilot.invalid/{name}"
            insert(db, "topic_shots", id="shot_" + name, topic_id=topic_id, source_url=url, source_title=text, author="Пілот",
                   license_terms="", visual_tags=json.dumps(tags), is_clean=1, created_at=ts, look=look, **made)
    return len(rows)
