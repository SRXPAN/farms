"""Turns the plan of the show into clips and tracks: who stands where, what is drawn and what went wrong."""

from __future__ import annotations

from collections.abc import Callable
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any

import cv2

import backdrop
import gaze
import lipsync
import mascot
from art_layers import dress
from ass_builder import HOOK_DURATION_MS
from host import Act, digest, track, voice_of
from layout import BARE, Box, Spot, card, corner, covered, spots, subtitle_top
from lipsync import FPS
from smart_crop import _detect_face_boxes, _resolve_yunet_path

HIDDEN = 0.3  # a face hidden by more than this is lost for the viewer
MAIN = 0.1  # more of the main thing behind the host is lost: below it he only touches the edge (28 scenes of the pilot)
HABIT = 0.05  # the other side must be better by this much to change the side of the brand
SMALLER = 0.7
SHOWS = ("shot", "corner", *BARE)
POSES = ("idle", "wave", "point", "cheer", "think", "shrug", "hold")
FACES = ("open", "closed", "happy", "wide", "left", "right", "up", "squint", "sad", "angry")


@dataclass
class Staged:
    scenes: list[dict[str, Any]]
    tracks: list[dict[str, Any]] = field(default_factory=list)
    report: list[dict[str, Any]] = field(default_factory=list)
    problem: str = ""


@dataclass
class Span:
    """One planned scene: its segments and its frames in the video."""

    number: int
    show: str
    segments: list[int]
    first: int
    last: int
    spec: dict[str, Any]


def planned(scenes: list[dict[str, Any]]) -> bool:
    return any(s.get("show") for s in scenes)


def bare(scene: dict[str, Any]) -> bool:
    """A scene that is drawn: it has no file and must not be asked for one."""
    return scene.get("show") in BARE


def choice(value: Any, allowed: tuple[str, ...], usual: str) -> str:
    """Only values of a short list reach the file names of the layers."""
    text = str(value or "")
    if text and text not in allowed:
        raise ValueError(f"невідоме значення сцени: {text[:40]}")
    return text or usual


def spans(scenes: list[dict[str, Any]], spec: dict[str, Any] | None) -> list[Span]:
    acts = {int(a["scene"]): a for a in (spec or {}).get("scenes") or [] if a.get("scene")}
    out: list[Span] = []
    at = 0
    for i, s in enumerate(scenes):
        count, number = int(s["frames"]), int(s.get("scene") or i + 1)
        if out and out[-1].number == number:
            out[-1].segments.append(i)
            out[-1].last = at + count
        else:
            out.append(Span(number, choice(s.get("show"), SHOWS, "shot"), [i], at, at + count, acts.get(number) or {}))
        at += count
    return out


def faces_of(s: dict[str, Any], framing: dict[str, Any], root: Path) -> list[tuple[float, float, float, float]]:
    """Faces of a shot in pixels of the finished frame, where the same crop puts them. A single sighting is not
    trusted: the small detector sees faces in clouds and windows."""
    model, found = _resolve_yunet_path(project_root=root), []
    for img, k, dx, dy in gaze.seen(s, framing):
        h, w = img.shape[:2]
        small = cv2.resize(img, (480, max(1, round(h * 480 / w)))) if w > 480 else img
        found.append([(b[0] * w * k + dx, b[1] * h * k + dy, b[2] * w * k, b[3] * h * k) for b in _detect_face_boxes(cv2, small, model)])
    big = [[f for f in shot if f[2] * f[3] > 0.004 * 1080 * 1920] for shot in found]
    return [f for shot in big for f in shot] if sum(map(bool, big)) > 1 else []


def _choose(at: Span, sides: list[str], place: dict[str, Any], shots: list[tuple[dict[str, Any], dict[str, Any]]],
            root: Path) -> tuple[list[Spot], str, str, float]:
    """Where the host hides no face and the least of what the shot is about: the usual side or the other one,
    then without the large greeting, then smaller."""
    if at.show != "corner":
        found = spots(at.show, sides[0], **place)
        return found, sides[0], "" if found else "замало місця для ведучого поруч зі схемою", 0.0
    faces, maps = [f for s in shots for f in faces_of(*s, root)], [gaze.map_of(*s) for s in shots]
    pct = float(place.get("size_pct") or 38)
    tries = [(pct, bool(place.get("greet"))), (pct, False)]
    if not at.spec.get("size_pct"):  # the size the author gave to a scene stays
        tries.append((pct * SMALLER, False))

    def stand(side: str, size: float, greet: bool) -> tuple[bool, float, list[Spot], str]:
        found = spots(at.show, side, **(place | {"size_pct": size, "greet": greet}))
        box = found[0].box()
        return any(covered(f, box) > HIDDEN for f in faces), max(gaze.hidden(m, box) for m in maps), found, side

    for one in dict.fromkeys(tries):
        for face, share, found, side in sorted((stand(s, *one) for s in sides), key=lambda x: (x[0], x[1] + HABIT * (x[3] != sides[0]))):
            if not face and share <= MAIN:
                return found, side, "", share
    face, share, found, side = min((stand(s, pct, False) for s in sides), key=lambda x: x[0])
    return found, side, f"ведучий закриває {'обличчя' if face else 'головний предмет'} в кадрі", share


def floor_under(found: list[Spot]) -> list[tuple[int, int, int]]:
    return [(round(s.centre), round(s.feet), s.width) for s in found]


def acts_of(at: Span, found: list[Spot], enter: bool, greet: int) -> list[Act]:
    turns = [(str(t["who"]), int(t["start_ms"]) * FPS // 1000, -(-int(t["end_ms"]) * FPS // 1000)) for t in at.spec.get("turns") or []]
    if at.show == "dialogue" and {t[0] for t in turns} != {"a", "b"}:
        raise ValueError("діалог потребує реплік обох персонажів")
    hold = at.spec.get("hold_ms")
    return [Act(at.first, at.last, s, at.show, choice(at.spec.get("pose"), POSES, "idle"), choice(at.spec.get("eyes"), FACES, "open"),
                choice(at.spec.get("rest"), ("smile", "flat", "sad"), "smile"), choice(at.spec.get("prop"), ("card", "lens"), "") if s.who == "a" else "",
                str(at.spec.get("camera") or ""), at.last - at.first if hold is None else int(hold) * FPS // 1000, greet, enter, turns)
            for s in found]


def prepare(payload: dict[str, Any], scenes: list[dict[str, Any]], framings: list[dict[str, Any]], audio: str, words: list[dict[str, Any]],
            total: float, seed: str, root: Path, folder: Path, tick: Callable[[int, int], None] | None = None) -> Staged:
    """Draw the scenes without footage and the host of every scene. Finished parts of an earlier render are reused."""
    folder.mkdir(parents=True, exist_ok=True)
    spec = payload.get("mascot") if isinstance(payload.get("mascot"), dict) else None
    out, used, cast = Staged([dict(s) for s in scenes]), set(), {}
    who = "маскота немає"
    if spec:
        try:
            for name, part in (("a", spec), ("b", spec.get("partner"))):
                if part:
                    source, hue = mascot.source_of(part, root), float(part.get("hue") or 0)
                    cast[name] = (mascot.Character(source, hue), digest(source, hue))
        except (OSError, ValueError, KeyError) as exc:
            out.problem = who = str(exc)[:200]
            cast.clear()
    voice = voice_of(*lipsync.analyse(audio, words, sum(int(s["frames"]) for s in scenes)), seed) if cast else None
    top = subtitle_top((spec or {}).get("sub_pos_pct") or (payload.get("sub_style") or {}).get("pos_pct"), (spec or {}).get("sub_size"))
    hook_ms, before = HOOK_DURATION_MS if str(payload.get("hook_text") or "").strip() else 0, False
    plan = spans(scenes, spec)
    for at in plan:
        if tick:  # a long video takes minutes, and a silent adapter would be stopped
            tick(at.number, plan[-1].number)
        if payload.get("camera_motion", "mix") != "mix":  # the brand has fixed the movement
            at.spec = at.spec | {"camera": ""}
        hook, greets = at.first * 1000 < hook_ms * FPS, at.first == 0 and at.show == "corner"
        entry: dict[str, Any] = {"scene": at.number, "host": False, "side": "", "pose": "", "reused": True, "problem": ""}
        found: list[Spot] = []
        if at.show != "shot":
            wants = 2 if at.show == "dialogue" else 1
            if len(cast) < wants:
                if at.show != "scheme" or spec:
                    entry["problem"] = who if not cast else "немає другого персонажа"
            else:
                place = {"size_pct": at.spec.get("size_pct") or spec.get("size_pct"), "words": top, "hook": hook, "greet": greets}
                fixed = choice(at.spec.get("side"), ("left", "right"), "")
                side = fixed or ("left" if at.show != "corner" else str(spec.get("side") or "left"))
                sides = [side] if fixed or at.show != "corner" else [side, "left" if side == "right" else "right"]
                found, side, entry["problem"], share = _choose(at, sides, place, [(scenes[i], framings[i]) for i in at.segments], root)
                if entry["problem"] and not fixed:
                    found = []  # an optional host leaves the picture instead of hiding it
                if found:
                    entry |= {"host": True, "side": side, "box": found[0].box(), "boxes": [s.box() for s in found], "floor": floor_under(found), "hides": round(share, 2)}
        if at.show in BARE:
            graphic = scenes[at.segments[0]].get("graphic") if at.show == "scheme" else None
            box: Box | None = card(top, hook, found[0] if found else None) if graphic else None
            path, old = backdrop.clip(graphic, box, str(at.spec.get("emotion") or scenes[at.segments[0]].get("emotion") or ""), at.last - at.first,
                                      root / "data" / "assets" / "fonts", folder, floor_under(found))
            used.add(path)
            entry |= {"reused": old, "graphic_box": box}
            for i in at.segments:
                out.scenes[i]["shot_path"] = str(path)
        greet = int(spec.get("hook_ms") or 0) * FPS // 1000 if spec and greets else 0
        try:
            for a in acts_of(at, found, not before, greet) if found else []:
                person, mark = cast[a.spot.who]
                if a.spot.who == "a" and "art" in at.spec:  # an empty choice still names the layers of a library host
                    person, mark = dress(person, mark, at.spec["art"] or {}, a, voice, entry)
                path, old = track(person, mark, a, voice, folder)
                used.add(path)
                x, y = corner(a.spot)
                out.tracks.append({"path": str(path), "x": x, "y": y, "start": at.first / FPS, "scene": at.number, "side": entry["side"]})
                entry["reused"] = entry["reused"] and old
                if a.spot.who == "a" and person.layered:
                    entry["pose"] = "hold" if a.prop else a.pose
        except (OSError, ValueError, KeyError, RuntimeError) as exc:
            out.tracks = [t for t in out.tracks if t["scene"] != at.number]
            entry |= {"host": False, "problem": str(exc)[:200]}
        before = entry["host"]
        out.report.append(entry)
    for old in folder.iterdir():  # parts of the plan before this one
        if old not in used:
            old.unlink(missing_ok=True)
    return out
