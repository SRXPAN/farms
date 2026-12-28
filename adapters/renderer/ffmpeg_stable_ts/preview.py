"""One real frame of a scene for the studio, drawn by the same code as the video, words included."""

from __future__ import annotations

import json
import subprocess
from pathlib import Path
from types import SimpleNamespace
from typing import Any

import cv2
import numpy as np

import backdrop
import cards
import mascot
from art_layers import dress
from ass_builder import build_ass
from host import Voice, picture
from layout import card, corner, subtitle_top
from multi_scene import relative_subs, scene_filter
from smart_crop import detect_framing
from stage import SHOWS, Span, _choose, acts_of, bare, choice, faces_of, floor_under

AT = 45  # frames after the start: the gesture is up, the entrance is over


def _photo(scene: dict[str, Any], framing: dict[str, Any], motion: str) -> np.ndarray:
    """The same crop as in the video, one frame after the start of the scene."""
    graph = scene_filter(0, AT + 1, framing.get("path", 0.5), motion, str(framing.get("mode") or "crop"))
    proc = subprocess.run(["ffmpeg", "-v", "error", "-stream_loop", "-1", "-t", "4", "-i", str(scene["shot_path"]), "-filter_complex",
                           f"{graph};[v0]select='eq(n,{AT})'[one]", "-map", "[one]", "-frames:v", "1", "-f", "rawvideo", "-pix_fmt", "rgb24", "-"], capture_output=True, check=False)
    if len(proc.stdout) != backdrop.W * backdrop.H * 3:
        raise ValueError("кадр не читається")
    return np.frombuffer(proc.stdout, np.uint8).reshape(backdrop.H, backdrop.W, 3).copy()


def measure_captions(req: Any, h: SimpleNamespace) -> Any:
    """The subtitles of a finished voice measured with a look that is not saved yet. Nothing is drawn."""
    p, seen = req.payload, {}
    try:
        words = json.loads(Path(str(p["words_path"])).read_text(encoding="utf-8"))
        build_ass({"segments": [{"start_ms": 0, "end_ms": 1 << 40, "text": "", "words": words}] if words else []}, 0, float(p["seconds"]),
                  style=p.get("sub_style") if isinstance(p.get("sub_style"), dict) else None, lang=str(p.get("language") or ""), seen=seen)
    except (OSError, ValueError, KeyError, TypeError) as exc:
        return h.AdapterResult(ok=False, error_code="INVALID_MEDIA", error_reason=str(exc)[:300])
    return h.AdapterResult(ok=True, data={"captions": seen})


def render_frame(req: Any, workdir: Path, root: Path, h: SimpleNamespace) -> Any:
    p, scene = req.payload, dict(req.payload.get("scene") or {})
    spec = p.get("mascot") if isinstance(p.get("mascot"), dict) else None
    try:
        out, data = compose(p, scene, spec, root)
    except (OSError, ValueError, KeyError, TypeError) as exc:
        return h.AdapterResult(ok=False, error_code="INVALID_MEDIA", error_reason=str(exc)[:300])
    plain = workdir / "frame.png"
    cv2.imencode(".png", cv2.cvtColor(out, cv2.COLOR_RGB2BGR))[1].tofile(plain)
    words = str(p.get("text") or "").split()[:4]
    timed = [{"word": w, "start_ms": 0, "end_ms": 900} for w in words]
    note = str(scene.get("note") or "")
    ass = build_ass({"segments": [{"start_ms": 0, "end_ms": 900, "text": " ".join(words), "words": timed}] if timed else []}, 0, 1.0,
                    hook_text=str(p.get("hook_text") or ""), style=p.get("sub_style") if isinstance(p.get("sub_style"), dict) else None,
                    notes=[(0, 1000, note)] if note else [])
    subs = workdir / "frame.ass"
    subs.write_text(ass, encoding="utf-8")
    rel, staged = relative_subs(subs, ass, root, req.job_id)
    part = workdir / "frame.part.jpg"
    try:
        proc = subprocess.run(["ffmpeg", "-y", "-v", "error", "-loop", "1", "-t", "1", "-i", str(plain), "-vf",
                               f"ass=filename='{rel}':fontsdir='data/assets/fonts',select='eq(n,10)',scale=540:960", "-frames:v", "1", "-q:v", "3", str(part)],
                              cwd=str(root), capture_output=True, text=True, encoding="utf-8", errors="replace", check=False)
    finally:
        if staged:
            staged.unlink(missing_ok=True)
    if proc.returncode != 0 or not part.is_file():
        return h.AdapterResult(ok=False, error_code="INVALID_MEDIA", error_reason=f"кадр не склався: {proc.stderr[:200]}")
    data["frame_path"] = str(h.atomic_finalize(part, workdir / "frame.jpg"))
    return h.AdapterResult(ok=True, data=json.loads(json.dumps(data)))


def compose(p: dict[str, Any], scene: dict[str, Any], spec: dict[str, Any] | None, root: Path) -> tuple[np.ndarray, dict[str, Any]]:
    """The picture without words, and where its parts stand."""
    show = choice(scene.get("show"), SHOWS, "shot")
    act = (spec or {}).get("scenes") or [{}]
    top = subtitle_top((p.get("sub_style") or {}).get("pos_pct"), (p.get("sub_style") or {}).get("size"))
    hook, data = bool(str(p.get("hook_text") or "").strip()), {"host": False, "problem": "", "side": "", "subtitle_top": top}
    count = max(AT + 1, int(scene.get("frames") or 90))
    at = Span(1, show, [0], 0, count, act[0])
    framing = {"mode": "drawn"} if bare(scene) else detect_framing(Path(str(scene.get("shot_path") or "")), count, root)
    found, side = [], choice(at.spec.get("side"), ("left", "right"), "")
    if show != "shot" and spec:
        place = {"size_pct": at.spec.get("size_pct") or spec.get("size_pct"), "words": top, "hook": hook}
        sides = [side] if side else ["left"] if show != "corner" else [str(spec.get("side") or "left")]
        if show == "corner" and not side:
            sides.append("left" if sides[0] == "right" else "right")
        found, side, data["problem"] = _choose(at, sides, place, faces_of(scene, framing, root) if show == "corner" else [])
        if data["problem"] and not at.spec.get("side"):
            found = []
    elif show not in ("shot", "scheme"):
        raise ValueError("маскота вимкнено")
    graphic = scene.get("graphic") if show == "scheme" else None
    if bare(scene):
        box = card(top, hook, found[0] if found else None) if graphic else None
        art = np.asarray(cards.draw(graphic, box[2], box[3], 1.0, root / "data" / "assets" / "fonts")) if box else None
        out = backdrop.frame(box, backdrop.colour_of(graphic, str(scene.get("emotion") or "")), AT, art, backdrop.floor_of(floor_under(found)))
        data["graphic_box"] = box
    else:
        out = _photo(scene, framing, str(scene.get("camera") or "mix"))
    if show == "dialogue":
        at.spec = at.spec | {"turns": [{"who": "a", "start_ms": 0, "end_ms": 2000}, {"who": "b", "start_ms": 2000, "end_ms": 3000}]}
    voice = Voice(["C"] * count, np.full(count, 0.6), [False] * count)
    for a in acts_of(at, found, False, 0) if found else []:
        part = spec if a.spot.who == "a" else spec.get("partner")
        if not part:
            raise ValueError("немає другого персонажа")
        who = mascot.Character(mascot.source_of(part, root), float(part.get("hue") or 0))
        if a.spot.who == "a" and "art" in at.spec:  # an empty choice still names the layers of a library host
            who, _ = dress(who, "", at.spec["art"] or {}, a, voice, data)
        backdrop.put(out, picture(who, a, voice, min(AT, max(0, a.hold - 1)) if a.pose != "idle" else AT, mascot.outline_of(a.spot.width), True), *corner(a.spot))
        if a.spot.who == "a":
            data |= {"host": True, "side": side, "box": a.spot.box(), "motion": "full" if who.layered else "flat"}
    return out, data
