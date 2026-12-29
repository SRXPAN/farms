"""Compares the finished MP4 with the plan it was made from. It measures and names, the core decides.

A drawn scene has no unknown pixels: its background, its card and its words can be drawn once more from the data of the
script and laid over the frame of the file. Footage is found again inside its own shot. The voice is found again line by
line in the sound of the file. What cannot be measured is said to be unknown and never counts as good.
"""

from __future__ import annotations

import subprocess
from collections.abc import Iterator
from concurrent.futures import ThreadPoolExecutor
from itertools import islice
from pathlib import Path
from types import SimpleNamespace
from typing import Any

import cv2
import numpy as np

import backdrop
import cards
from layout import BARE
from multi_scene import relative_subs
from shotmatch import shot_at
from soundmatch import lines_of, sound

W, H, FPS = 1080, 1920, 30
SMALL = (72, 128)
EDGE = 6  # frames kept away from a cut, where a transition may blend two pictures
INK = 48  # a stroke of a letter that is there or not changes the brightness by more
STROKE = 40  # pixels of one changed stroke; the noise of the encoder never holds together like this
ALIEN = 26  # a foreign picture over the dark room is brighter by more
PATCH = 9000  # pixels, about 95 x 95: the smallest foreign picture worth a stop
JUMP = 24.0  # mean brightness change of a hard cut
BLINK = 45.0  # the same inside the place of the host: gestures give up to 29, a lost or covered host 60 and more
Text = tuple[np.ndarray, np.ndarray]


def note(scene: int, frame: int, what: str, state: str, value: float = 0.0) -> dict[str, Any]:
    return {"scene": scene, "at_ms": round(frame * 1000 / FPS), "what": what, "state": state, "value": round(float(value), 3)}


def run(args: list[str], root: Path) -> bytes:
    proc = subprocess.run(["ffmpeg", "-v", "error", *args], cwd=str(root), capture_output=True, check=False)
    if proc.returncode != 0:
        raise RuntimeError(proc.stderr.decode("utf-8", "replace").strip()[:200] or "FFmpeg не прочитав файл")
    return proc.stdout


def pick(frames: list[int]) -> str:
    return "select='" + "+".join(f"eq(n,{f})" for f in frames) + "'"


def stream(args: list[str], size: int, count: int, root: Path) -> Iterator[bytes]:
    """Frames one by one: a minute of full pictures would not fit the memory."""
    proc = subprocess.Popen(["ffmpeg", "-v", "error", *args, "-fps_mode", "passthrough", "-f", "rawvideo", "-"], cwd=str(root), stdout=subprocess.PIPE, stderr=subprocess.DEVNULL)
    try:
        for _ in range(count):
            raw = proc.stdout.read(size)
            if len(raw) < size:
                return
            yield raw
    finally:
        proc.stdout.close()
        proc.kill()
        proc.wait()


def stills(video: str, frames: list[int], root: Path) -> Iterator[np.ndarray]:
    """The chosen frames in grey, full size."""
    for raw in stream(["-i", video, "-map", "0:v:0", "-vf", f"{pick(frames)},scale={W}:{H},format=gray"], W * H, len(frames), root):
        yield np.frombuffer(raw, np.uint8).reshape(H, W)


def film(video: str, root: Path) -> np.ndarray:
    """Every frame, tiny: enough to see a cut nobody has planned."""
    raw = run(["-i", video, "-map", "0:v:0", "-vf", f"scale={SMALL[0]}:{SMALL[1]}:flags=area,format=gray", "-fps_mode", "passthrough", "-f", "rawvideo", "-"], root)
    size = SMALL[0] * SMALL[1]
    return np.frombuffer(raw, np.uint8, len(raw) // size * size).reshape(-1, SMALL[1], SMALL[0])


def words_layer(rel_ass: str, frames: list[int], root: Path) -> Iterator[Text]:
    """The subtitles alone as (brightness over black, opacity). They come from the same file the montage used."""
    total = (max(frames) + 2) / FPS
    side = [f"color=c={c}:s={W}x{H}:r={FPS}:d={total:.3f},format=gray" for c in ("black", "white")]
    ass = f"{pick(frames)},format=yuv444p,ass=filename='{rel_ass}':fontsdir='data/assets/fonts',format=gray"
    for raw in stream(["-filter_complex", f"{side[0]},{ass}[a];{side[1]},{ass}[b];[a][b]vstack[o]", "-map", "[o]"], 2 * W * H, len(frames), root):
        dark, light = np.frombuffer(raw, np.uint8).reshape(2, H, W)
        yield dark, 1 - np.clip(light.astype(np.float32) - dark, 0, 255) / 255


def samples(cut: dict[str, Any], last: bool) -> list[int]:
    """Start, middle and end of one scene, away from the transitions."""
    a, b = int(cut["first"]), int(cut["end"])
    marks = [a + (2 if a == 0 else EDGE), a + min(backdrop.ENTER + 6, (b - a) // 2), (a + b) // 2, b - (2 if last else EDGE)]
    return sorted({min(b - 1, max(a, m)) for m in marks})


def blobs(mask: np.ndarray) -> tuple[int, tuple[int, int, int, int]]:
    """The largest connected part of a mask and its box."""
    count, _, stats, _ = cv2.connectedComponentsWithStats(mask.astype(np.uint8), connectivity=8)
    if count < 2:
        return 0, (0, 0, 0, 0)
    k = 1 + int(np.argmax(stats[1:, cv2.CC_STAT_AREA]))
    return int(stats[k, cv2.CC_STAT_AREA]), tuple(int(v) for v in stats[k, :4])


def grown(box: list[int], share: float) -> tuple[slice, slice]:
    """A box with a margin: hands and hops of the host leave the drawn figure a little."""
    x, y, w, h = box
    dx, dy = w * share, h * share * 0.6
    return slice(max(0, round(y - dy)), min(H, round(y + h + dy))), slice(max(0, round(x - dx)), min(W, round(x + w + dx)))


class Drawn:
    """The expected picture of one drawn scene without its host."""

    def __init__(self, cut: dict[str, Any], fonts: Path) -> None:
        self.cut, self.fonts = cut, fonts
        self.graphic, self.box = cut.get("graphic"), cut.get("graphic_box")
        self.colour = backdrop.colour_of(self.graphic, str(cut.get("emotion") or ""))
        self.floor = backdrop.floor_of([tuple(f) for f in cut.get("floor") or []])

    def at(self, frame: int) -> np.ndarray:
        f, art = frame - int(self.cut["first"]), None
        if self.graphic and self.box:
            art = np.asarray(cards.draw(self.graphic, self.box[2], self.box[3], min(f, backdrop.ENTER - 1) / (backdrop.ENTER - 1), self.fonts))
        return cv2.cvtColor(backdrop.frame(self.box, self.colour, f, art, self.floor), cv2.COLOR_RGB2GRAY)


def look_drawn(cut: dict[str, Any], frame: int, real: np.ndarray, words: Text, plan: Drawn) -> list[dict[str, Any]]:
    want = plan.at(frame).astype(np.float32) * (1 - words[1]) + words[0]
    diff = cv2.blur(np.abs(real.astype(np.float32) - want), (3, 3))
    n, out = int(cut["scene"]), []
    people = np.zeros((H, W), bool)
    for box in cut.get("boxes") or []:
        people[grown(box, 0.22)] = True
        x, y, w, h = box
        body = diff[max(0, y):y + h, max(0, x):x + w]
        seen = float((body > 18).mean()) if body.size else 0.0
        out.append(note(n, frame, "host", "ok" if seen > 0.2 else "bad", seen))
    free = ~people
    if plan.graphic and plan.box and frame - int(cut["first"]) > backdrop.ENTER:  # the card has come to rest
        x, y, w, h = plan.box
        inside = np.zeros((H, W), bool)
        inside[y:y + h, x:x + w] = True
        rest = cv2.dilate((words[1] > 0.02).astype(np.uint8), np.ones((5, 5))).astype(bool)
        worst, _ = blobs((diff > INK) & inside & free & ~rest)
        out.append(note(n, frame, "card", "bad" if worst >= STROKE else "ok", worst))
    if plan.box:
        x, y, w, h = plan.box
        free[max(0, y - 40):y + h + 40, x:x + w] = False
    alien, _ = blobs((cv2.blur(diff, (9, 9)) > ALIEN) & free)
    out.append(note(n, frame, "scene", "bad" if alien >= PATCH else "ok", alien))
    return out


def lost_words(real: np.ndarray, words: Text) -> float | None:
    """Share of the solid parts of the letters that do not show. None when there are no words."""
    solid = cv2.erode((words[1] > 0.97).astype(np.uint8), np.ones((3, 3))).astype(bool) & (words[0] > 90)
    if solid.sum() < 400:
        return None
    return float((np.abs(real[solid].astype(np.float32) - words[0][solid]) > 60).mean())


def look_words(n: int, frame: int, real: np.ndarray, words: Text, rel: str, root: Path) -> list[dict[str, Any]]:
    lost = lost_words(real, words)
    if lost is not None and lost > 0.25:  # a caption may change one frame earlier or later than in the montage
        lost = min([lost, *(x for near in words_layer(rel, [max(0, frame - 1), frame + 1], root) if (x := lost_words(real, near)) is not None)])
    return [] if lost is None else [note(n, frame, "words", "bad" if lost > 0.25 else "ok", lost)]


def jumps(tiny: np.ndarray, cuts: list[dict[str, Any]]) -> list[int]:
    """Hard changes of the picture away from every planned cut."""
    if len(tiny) < 2:
        return []
    step = np.abs(np.diff(tiny.astype(np.int16), axis=0)).mean(axis=(1, 2))
    planned = [int(c["first"]) for c in cuts]
    return [int(f) + 1 for f in np.flatnonzero(step > JUMP) if all(abs(int(f) + 1 - p) > EDGE for p in planned)]


def moved(a: np.ndarray, b: np.ndarray, box: list[int]) -> float:
    """How much the place of the host has changed between two near frames, after a hop or a bow is taken away."""
    k, (x, y, w, h) = SMALL[0] / W, box
    top, bottom, left, right = (round(v * k) for v in (y + 0.1 * h, y + 0.9 * h, x + 0.2 * w, x + 0.8 * w))
    top, left, bottom, right = max(4, top), max(2, left), min(SMALL[1] - 4, bottom), min(SMALL[0] - 2, right)
    if bottom - top < 4 or right - left < 4:
        return 0.0
    want = b[top:bottom, left:right].astype(np.int16)
    return min(float(np.abs(a[top + dy:bottom + dy, left + dx:right + dx] - want).mean()) for dy in range(-4, 5) for dx in range(-2, 3))


def blinks(tiny: np.ndarray, cuts: list[dict[str, Any]]) -> list[dict[str, Any]]:
    """The host missing for a frame or two where scenes meet."""
    out = []
    for i, c in enumerate(cuts):
        first, end = int(c["first"]), min(int(c["end"]), len(tiny))
        pairs = [(end - 1, end - 4), (end - 2, end - 4)]
        if i and cuts[i - 1].get("boxes"):  # the first host of a row comes in from the floor
            pairs += [(first, first + 3), (first + 1, first + 3)]
        if end - first < 12:
            continue
        lost = [(f, d) for box in c.get("boxes") or [] for f, near in pairs if (d := moved(tiny[f], tiny[near], box)) > BLINK]
        if lost:
            out.append(note(int(c["scene"]), lost[0][0], "blink", "bad", lost[0][1]))
    return out


def covered(tiny: np.ndarray, cuts: list[dict[str, Any]]) -> list[dict[str, Any]]:
    """Something that appears over the host inside a scene. The drawn plan leaves his place out, so only the change tells."""
    out = []
    for c in cuts:
        inside = range(int(c["first"]) + EDGE + 2, min(int(c["end"]) - EDGE, len(tiny)))
        hit = next(((f, d) for f in inside for box in c.get("boxes") or [] if (d := moved(tiny[f - 1], tiny[f], box)) > BLINK), None)
        if hit:
            out.append(note(int(c["scene"]), hit[0], "scene", "bad", hit[1]))
    return out


def scene_at(cuts: list[dict[str, Any]], frame: int) -> dict[str, Any]:
    return next((c for c in cuts if int(c["first"]) <= frame < int(c["end"])), cuts[-1])


def inspect(p: dict[str, Any], workdir: Path, root: Path, job: str, tick: Any = None) -> dict[str, Any]:
    video, cuts = str(p["video_path"]), list(p["cuts"])
    subs = Path(str(p["subs_path"]))
    rel, staged = relative_subs(subs, subs.read_text(encoding="utf-8"), root, job)
    try:
        tiny = film(video, root)
        planned = int(cuts[-1]["end"])
        found = [note(int(cuts[-1]["scene"]), planned, "end", "bad" if len(tiny) > planned + EDGE else "ok", len(tiny) - planned)]
        found += blinks(tiny, cuts) + covered(tiny, cuts)
        extra = jumps(tiny, cuts)[:12]
        frames = {f: c for i, c in enumerate(cuts) for f in samples(c, i == len(cuts) - 1)} | {min(f + 1, len(tiny) - 1): scene_at(cuts, f + 1) for f in extra}
        frames = {f: c for f, c in frames.items() if f < len(tiny)}
        order = sorted(frames)
        plans = {int(c["first"]): Drawn(c, root / "data" / "assets" / "fonts") for c in cuts if c.get("show") in BARE}

        def look(f: int, real: np.ndarray, text: Text) -> list[dict[str, Any]]:
            cut = frames[f]
            out = look_words(int(cut["scene"]), f, real, text, rel, root)
            if cut.get("show") in BARE:
                return out + look_drawn(cut, f, real, text, plans[int(cut["first"])])
            return [*out, note(int(cut["scene"]), f, "shot", *shot_at(cut, f, real, text[1], p.get("overlays_ms") or {}))]

        views, done = zip(order, stills(video, order, root), words_layer(rel, order, root), strict=False), 0
        with ThreadPoolExecutor(max_workers=4) as pool:
            while batch := list(islice(views, 4)):  # four full pictures at a time keep the memory flat
                for part in pool.map(lambda v: look(*v), batch):
                    found += part
                done += len(batch)
                if tick:
                    tick(done, len(order))
        found += [note(int(frames[f]["scene"]), f, "scene", "unknown") for f in order[done:]]
    finally:
        if staged:
            staged.unlink(missing_ok=True)
    return {"looks": found, "frames": len(order), "jumps": [round(f * 1000 / FPS) for f in extra],
            "lines": lines_of(sound(str(p.get("audio_path") or ""), root), sound(video, root), list(p.get("lines") or []))}


def check(req: Any, workdir: Path, root: Path, h: SimpleNamespace) -> Any:
    try:
        data = inspect(req.payload, workdir, root, req.job_id, lambda n, of: h.emit_step(req, "RUNNING", 10 + 80 * n // max(1, of), "звірка відео з планом"))
    except (OSError, ValueError, KeyError, TypeError, RuntimeError, cv2.error) as exc:
        return h.AdapterResult(ok=False, error_code="TRANSIENT_ERROR", error_reason=f"звірка відео: {str(exc)[:200]}")
    h.emit_step(req, "DONE", 100, "відео звірено з планом")
    return h.AdapterResult(ok=True, data=data)
