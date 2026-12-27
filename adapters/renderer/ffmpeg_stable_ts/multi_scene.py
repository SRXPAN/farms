"""multi_scene mode (Topic Autopilot): voice-timed montage of silent shots in 9:16.

Each silent shot is trimmed to the cumulative frame boundary. Optional verified local audio
is mixed under narration. Original footage audio never reaches the output.
"""

from __future__ import annotations

import hashlib
import json
import os
import subprocess
import tempfile
from contextlib import suppress
from pathlib import Path
from types import SimpleNamespace
from typing import Any
from uuid import uuid4

import beats
from ass_builder import HOOK_DURATION_MS, build_ass
from covers import covers
from mascot import render_track
from mixer import _music_volume, mix_audio, sfx_cuts
from overlays import apply_cover_sticker, prepare_overlay
from polish import accents, bed, punch_ins, punch_zoom
from smart_crop import PATH_POINTS, PATH_POINTS_SHORT, detect_framing
from stage import Staged, bare, planned, prepare


def motion_index(i: int, motion: str) -> int:
    """Montage studio camera: zoom in, zoom out, pans left/right, or all four in turn (mix)."""
    if motion == "zoom_in":
        return 0
    if motion == "zoom_out":
        return 2
    if motion == "pan":
        return (1, 3)[i % 2]
    return i % 4


def focus_expr(focus: Any, frames: int) -> str:
    """Horizontal subject center as an FFmpeg expression of the frame number n: a constant for a
    still subject, otherwise a piecewise-linear path through PATH_POINTS (or PATH_POINTS_SHORT)."""
    points = [focus] if isinstance(focus, (int, float)) else list(focus or [0.5])
    xs = [min(0.85, max(0.15, float(x))) for x in points]
    if len(xs) == len(PATH_POINTS):
        anchors = PATH_POINTS
    elif len(xs) == len(PATH_POINTS_SHORT):
        anchors = PATH_POINTS_SHORT
    else:
        return f"{xs[len(xs) // 2]:.3f}"
    p = f"(n/{max(1, frames - 1)})"
    expr = f"{xs[-1]:.3f}"
    for k in range(len(xs) - 2, -1, -1):
        a, b = anchors[k], anchors[k + 1]
        seg = f"{xs[k]:.3f}+({xs[k + 1]:.3f}-{xs[k]:.3f})*({p}-{a})/{b - a:.3f}"
        expr = f"if(lt({p},{b}),{seg},{expr})"
    return f"if(lt({p},{anchors[0]}),{xs[0]:.3f},{expr})"


def scene_filter(i: int, frames: int, focus_x: Any = 0.5, motion: str = "mix",
                 mode: str = "crop", punches: list[int] | None = None) -> str:
    """One frame in, one out. Smoothstep crop or blurred 9:16 fill when two faces are wide. A drawn scene already
    has its size and its own movement."""
    if mode == "drawn":
        return f"[{i}:v]fps=30,trim=end_frame={frames},setpts=PTS-STARTPTS,setsar=1,format=yuv420p[v{i}]"
    if mode == "blur_fill":
        return (f"[{i}:v]fps=30,trim=end_frame={frames},setpts=PTS-STARTPTS,"
                f"split[bg{i}][fg{i}];"
                f"[bg{i}]scale=1080:1920:force_original_aspect_ratio=increase,"
                f"crop=1080:1920,boxblur=20:5[b{i}];"
                f"[fg{i}]scale=1080:-2[f{i}];"
                f"[b{i}][f{i}]overlay=(W-w)/2:(H-h)/2,setsar=1,format=yuv420p[v{i}]")
    fx = focus_expr(focus_x, frames)
    progress = f"(on/{max(1, frames - 1)})"
    ease = f"({progress}*{progress}*(3-2*{progress}))"
    modes = [
        (f"1+0.08*{ease}", "0.5", "0.5"),
        ("1.10", ease, "0.52"),
        (f"1.08-0.08*{ease}", "0.5", "0.5"),
        ("1.10", f"(1-{ease})", "0.45"),
    ]
    zoom, x, y = modes[motion_index(i, motion)]
    zoom += punch_zoom(punches or [])
    return (f"[{i}:v]fps=30,trim=end_frame={frames},setpts=PTS-STARTPTS,"
            f"crop=w='min(iw,ih*9/16)':h='min(ih,iw*16/9)':x='max(0,min(iw-ow,iw*({fx})-ow/2))',"
            "scale=2160:3840,setsar=1,format=yuv420p,"
            f"zoompan=z='{zoom}':x='(iw-iw/zoom)*{x}':y='(ih-ih/zoom)*{y}':d=1:s=1080x1920:fps=30[v{i}]")


def build_command(scenes: list[dict[str, Any]], audio: str, music: str | None, rel_ass: str,
                  enc: str, out: Path, sfx: str | None = None, meme: str | None = None,
                  focus_xs: list[Any] | None = None, has_hook: bool = False,
                  overlay: str | Path | None = None, music_volume: float = 0.22,
                  ducking: bool = True, placed: dict[str, list[int]] | None = None,
                  motion: str = "mix", duck_db: Any = None, sfx_pct: Any = None,
                  lufs: Any = None, framings: list[dict[str, Any]] | None = None,
                  punches: list[list[int]] | None = None, mascot: dict[str, Any] | None = None,
                  music_skip: float = 0.0, tracks: list[dict[str, Any]] | None = None) -> list[str]:
    n = len(scenes)
    cmd = ["ffmpeg", "-y", "-hide_banner", "-loglevel", "error"]
    durs = [max(0.4, int(s["duration_ms"]) / 1000.0) for s in scenes]
    for s, d in zip(scenes, durs, strict=True):
        cmd += ["-stream_loop", "-1", "-t", f"{d + 0.25:.3f}", "-i", str(s["shot_path"])]
    cmd += ["-i", audio]
    fxs = focus_xs if focus_xs and len(focus_xs) == n else [0.5] * n
    punches = punches or [[]] * n
    if framings and len(framings) == n:
        graph = [
            scene_filter(i, int(scenes[i].get("frames", round(d * 30))),
                         framings[i].get("path", 0.5), camera_of(scenes[i], motion), str(framings[i].get("mode") or "crop"), punches[i])
            for i, d in enumerate(durs)
        ]
    else:
        graph = [scene_filter(i, int(scenes[i].get("frames", round(d * 30))), fxs[i], motion, punches=punches[i])
                 for i, d in enumerate(durs)]
    graph.append("".join(f"[v{i}]" for i in range(n)) + f"concat=n={n}:v=1:a=0[vcat]")
    cuts = [sum(int(s["duration_ms"]) for s in scenes[:j]) / 1000 for j in range(1, n)]
    # Only blend around selected boundaries. No overlap, black fade or change in timeline length.
    turns = accents(scenes)
    enable = "+".join(f"between(t,{t:.3f},{t + .08:.3f})" for t in (cuts[::3] if turns is None else turns))
    # tmix gives a picture out two frames late, so the lost tail is repeated and the late start is cut.
    blend = f"tpad=stop=2:stop_mode=clone,tmix=frames=3:weights='1 2 3':enable='{enable}',trim=start_frame=2,setpts=N/30/TB," if enable else ""
    hits = cuts if turns is None else turns
    if turns is not None and sfx_pct:  # the share of the brand is about all cuts, the story has already chosen
        sfx_pct = 100
    mix_audio(cmd, graph, n, music, sfx, hits, music_volume, ducking, duck_db, sfx_pct, lufs, music_skip, bed(scenes), sum(durs))
    video_in = "[vcat]"
    total_sec = sum(durs)
    next_idx = n + 1 + int(bool(music)) + int(bool(sfx and sfx_cuts(hits, sfx_pct)))
    start_at = min(2.0, total_sec * 0.25)
    # Keep the sticker out of the lower karaoke band. On longer videos
    # let the opening hook disappear before showing it above the subject.
    after_hook = HOOK_DURATION_MS / 1000 + 0.1
    if has_hook and total_sec >= after_hook + 2.5:
        start_at = after_hook
    if tracks is not None and meme and total_sec >= 3.0:
        start_at = free_moment(scenes, start_at, 2.5)
        meme = meme if start_at >= 0 else None
    if meme and total_sec >= 3.0:
        if placed is not None:
            placed["meme"] = [round(start_at * 1000), round(min(start_at + 2.5, total_sec) * 1000)]
        cmd += ["-i", meme]
        graph.append(
            f"[{next_idx}:v]trim=duration=2.5,setpts=PTS-STARTPTS+{start_at:.2f}/TB,"
            "colorkey=0x00ff00:0.28:0.12,scale=360:240:force_original_aspect_ratio=decrease:force_divisible_by=2[meme]"
        )
        graph.append(f"{video_in}[meme]overlay=x=W-w-170:y=520:eof_action=pass:shortest=0[vmeme]")
        video_in = "[vmeme]"
        next_idx += 1
    if overlay and total_sec >= 4.0:
        ov_start = max(start_at + 2.6, min(total_sec - 2.3, total_sec * 0.55)) if meme else max(
            after_hook if has_hook else 0.2, min(total_sec - 2.3, total_sec * 0.55)
        )
    if tracks is not None and overlay and total_sec >= 4.0:
        ov_start = free_moment(scenes, ov_start, 2.2)
        overlay = overlay if ov_start >= 0 else None
    if overlay and total_sec >= 4.0:
        if placed is not None and ov_start < total_sec:
            placed["overlay"] = [round(ov_start * 1000), round(min(ov_start + 2.2, total_sec) * 1000)]
        cmd += ["-loop", "1", "-t", "2.2", "-i", str(overlay)]
        graph.append(
            f"[{next_idx}:v]format=rgba,scale=280:280:force_original_aspect_ratio=decrease:force_divisible_by=2,"
            f"setpts=PTS-STARTPTS+{ov_start:.2f}/TB[ov]"
        )
        beside = mascot or next((t for t in tracks or [] if t["start"] <= ov_start), None)
        at = "120" if beside and beside["side"] == "right" else "W-w-120"
        graph.append(f"{video_in}[ov]overlay=x={at}:y=H-h-560:eof_action=pass:shortest=0[vov]")
        video_in = "[vov]"
        next_idx += 1
    if mascot:  # after the blend, so transitions never smear the character
        cmd += ["-i", mascot["path"]]
        graph.append(f"{video_in}{blend}null[vb]")
        graph.append(f"[vb][{next_idx}:v]overlay=x={mascot['x']}:y={mascot['y']}:eof_action=pass:shortest=0[vmas]")
        video_in, blend = "[vmas]", ""
    if tracks:
        # Both sides count frames of 1/30 s. Matroska rounds to milliseconds, and the host blinked where two scenes meet.
        graph.append(f"{video_in}{blend}settb=1/30,setpts=N[vb]")
        video_in, blend = "[vb]", ""
        for k, t in enumerate(tracks):
            # The offset belongs to the input, so FFmpeg reads a later track only when its time comes.
            cmd += ["-itsoffset", f"{t['start']:.4f}", "-i", t["path"]]
            graph.append(f"[{next_idx + k}:v]settb=1/30,setpts=N+{round(t['start'] * 30)}[h{k}]")
            graph.append(f"{video_in}[h{k}]overlay=x={t['x']}:y={t['y']}:eof_action=pass:shortest=0[vh{k}]")
            video_in = f"[vh{k}]"
    graph.append(f"{video_in}{blend}ass=filename='{rel_ass}':fontsdir='data/assets/fonts'[vout]")
    enc_args = ["-c:v", enc, "-preset", "veryfast", "-crf", "21"] if enc == "libx264" else ["-c:v", enc, "-b:v", "5M"]
    cmd += ["-filter_complex", ";".join(graph), "-map", "[vout]", "-map", "[aout]", *enc_args,
            "-fps_mode", "cfr", "-r", "30", "-pix_fmt", "yuv420p", "-c:a", "aac", "-b:a", "192k", "-ar", "48000",
            "-shortest", "-movflags", "+faststart", str(out)]
    return cmd


def camera_of(scene: dict[str, Any], motion: str) -> str:
    """The emotion of a scene moves the camera only when the brand left the movement to the farm."""
    return str(scene.get("camera") or motion) if motion == "mix" else motion


def free_moment(scenes: list[dict[str, Any]], want: float, length: float) -> float:
    """The nearest time after want when only footage is on the screen, or -1: a sticker must not hide a drawing."""
    at, start = 0.0, 0.0
    runs: list[tuple[float, float]] = []
    for s in [*scenes, {"show": "host", "duration_ms": 0}]:
        if bare(s):
            runs.append((start, at))
            start = at + int(s["duration_ms"]) / 1000
        at += int(s["duration_ms"]) / 1000
    return next((max(a, want) for a, b in runs if b - max(a, want) >= length), -1.0)


def words_transcript(words: list[dict[str, Any]]) -> dict[str, Any]:
    if not words:
        return {"segments": []}
    return {"segments": [{"start_ms": words[0]["start_ms"], "end_ms": words[-1]["end_ms"],
                          "text": " ".join(str(w["word"]) for w in words), "words": words}]}


def scene_notes(scenes: list[dict[str, Any]]) -> list[tuple[int, int, str]]:
    """Labels like «Illustration» on the timeline. Neighbouring shots with one label share it."""
    out: list[tuple[int, int, str]] = []
    at = 0
    for s in scenes:
        end, text = at + int(s["duration_ms"]), str(s.get("note") or "").strip()[:40]
        if text and out and out[-1][1] == at and out[-1][2] == text:
            out[-1] = (out[-1][0], end, text)
        elif text:
            out.append((at, end, text))
        at = end
    return out


def checked_copy(p: dict[str, Any], kind: str, root: Path, folder: Path) -> str | None:
    """Stage verified bytes so a file swap after selection cannot change a render."""
    if not p.get(f"{kind}_path"):
        return None
    source = Path(p[f"{kind}_path"]).resolve(strict=True)
    if source.parent != (root / "data" / "assets" / kind).resolve() or source.stat().st_size > 256 << 20:
        raise ValueError(kind)
    target = folder / (kind + source.suffix)
    checksum = hashlib.sha256()
    with source.open("rb") as src, target.open("xb") as dst:
        while chunk := src.read(1048576):
            checksum.update(chunk)
            dst.write(chunk)
    if checksum.hexdigest() != p.get(f"{kind}_sha256"):
        raise ValueError(kind)
    return str(target)


def relative_subs(subs: Path, ass: str, project_root: Path, job_id: str) -> tuple[str, Path | None]:
    """Subtitles path relative to FFmpeg's cwd, plus a staged copy the caller must delete.

    libass takes no drive letter, and a workdir on another Windows drive has no relative path.
    """
    try:
        return Path(os.path.relpath(subs.resolve(), project_root)).as_posix(), None
    except ValueError:
        staged = project_root / "temp" / f"_subs_{job_id}_{uuid4().hex[:8]}.ass"
        staged.parent.mkdir(parents=True, exist_ok=True)
        staged.write_text(ass, encoding="utf-8")
        return staged.relative_to(project_root).as_posix(), staged


def render(req: Any, workdir: Path, project_root: Path, encoders: list[str], h: SimpleNamespace) -> Any:
    """h carries main.py helpers (AdapterResult, emit_step, atomic_finalize, probe_input)."""
    p = req.payload
    scenes = list(p.get("scenes") or [])
    audio, words_path = str(p.get("audio_path") or ""), str(p.get("words_path") or "")
    missing = [s.get("shot_path") for s in scenes if not bare(s) and not Path(str(s.get("shot_path") or "")).is_file()]
    if not scenes or missing or not Path(audio).is_file() or not Path(words_path).is_file():
        return h.AdapterResult(ok=False, error_code="INVALID_MEDIA",
                               error_reason=f"multi_scene: бракує файлів (scenes={len(scenes)}, missing={missing[:3]})")
    words = json.loads(Path(words_path).read_text(encoding="utf-8"))
    total = sum(int(s["duration_ms"]) for s in scenes) / 1000.0
    style = p.get("sub_style") if isinstance(p.get("sub_style"), dict) else None
    seen: dict[str, Any] = {}
    boxes: list[dict[str, Any]] = []
    ass = build_ass(words_transcript(words), 0, total, hook_text=str(p.get("hook_text") or ""),
                    font_family=str(p.get("font_family") or "Montserrat"), style=style, lang=str(p.get("language") or ""), seen=seen, boxes=boxes,
                    keywords=[str(k) for k in p.get("keywords") or []], notes=scene_notes(scenes))
    subs_part = workdir / "subs.part.ass"
    subs_part.write_text(ass, encoding="utf-8")
    subs = h.atomic_finalize(subs_part, workdir / "subs.ass")
    rel_ass, staged_ass = relative_subs(subs, ass, project_root, req.job_id)
    try:
        return _montage(req, workdir, project_root, encoders, h, scenes, audio, total, words, subs, rel_ass, (seen, boxes))
    finally:
        if staged_ass:
            staged_ass.unlink(missing_ok=True)


def _montage(req: Any, workdir: Path, project_root: Path, encoders: list[str], h: SimpleNamespace,
             scenes: list[dict[str, Any]], audio: str, total: float, words: list[dict[str, Any]],
             subs: Path, rel_ass: str, text: tuple[dict[str, Any], list[dict[str, Any]]]) -> Any:
    p, (seen, boxes) = req.payload, text
    h.emit_step(req, "RUNNING", 30, f"монтаж {len(scenes)} сцен під голос + караоке-субтитри")
    part = workdir / "video.part.mp4"
    used, last_err = "", ""
    framings: list[dict[str, Any]] = [
        {"mode": "drawn", "path": [0.5]} if bare(s) else
        detect_framing(Path(str(s["shot_path"])), used_frames=int(s.get("frames") or 0) or None,
                       project_root=project_root) if p.get("smart_crop", True) else
        {"mode": "crop", "path": [0.5], "two_face_ambiguous": False} for s in scenes
    ]
    focus_xs: list[Any] = [fr["path"] for fr in framings]
    overlay_png: Path | None = None
    with tempfile.TemporaryDirectory(dir=workdir) as stage:
        try:
            music, sfx, meme, overlay_raw = (
                checked_copy(p, k, project_root, Path(stage))
                for k in ("music", "sfx", "memes", "overlays")
            )
        except (OSError, ValueError):
            return h.AdapterResult(ok=False, error_code="INVALID_MEDIA", error_reason="змінився дозволений медіафайл")
        overlay_png = prepare_overlay(Path(overlay_raw) if overlay_raw else None, project_root)
        placed: dict[str, list[int]] = {}
        pulse: dict[str, Any] = {}
        if music:
            pulse = beats.follow(music, total, beats.cut_times(scenes))
        if pulse:  # a drawn scene has any length, footage ends where its file ends
            scenes = beats.nudge([s | {"source_ms": 1 << 30} if bare(s) else s for s in scenes], pulse["beats"])
        punches = [[] if bare(s) else marks for s, marks in zip(scenes, punch_ins(scenes, words, p.get("pace_sec"), pulse.get("beats")), strict=True)]
        mascot, mascot_problem = None, ""
        staged = Staged(scenes)
        if planned(scenes):
            h.emit_step(req, "RUNNING", 45, "малюються ведучий і графіка")
            try:
                staged = prepare(p, scenes, framings, audio, words, total, req.job_id, project_root, workdir / "stage",
                                 lambda n, of: h.emit_step(req, "RUNNING", 45, f"малюються ведучий і графіка: сцена {n} з {of}"))
            except (OSError, ValueError, KeyError, TypeError, RuntimeError) as exc:
                return h.AdapterResult(ok=False, error_code="NEEDS_HUMAN", error_reason=f"мальовані сцени: {str(exc)[:200]}")
            scenes, mascot_problem = staged.scenes, staged.problem
        elif isinstance(p.get("mascot"), dict):
            h.emit_step(req, "RUNNING", 45, "маскот озвучує сценарій")
            try:
                mascot = render_track(p["mascot"], audio, words, total, req.job_id, project_root, Path(stage) / "mascot.mkv")
            except (OSError, ValueError, KeyError, RuntimeError) as exc:
                mascot_problem = str(exc)[:200]  # the video is still good without the character
        for enc in encoders:
            cmd = build_command(scenes, audio, music, rel_ass, enc, part, sfx, meme, focus_xs,
                                has_hook=bool(str(p.get("hook_text") or "").strip()),
                                overlay=overlay_png, music_volume=_music_volume(p),
                                ducking=bool(p.get("ducking", True)), placed=placed,
                                motion=str(p.get("camera_motion") or "mix"), duck_db=p.get("duck_db"),
                                sfx_pct=p.get("sfx_freq_pct"), lufs=p.get("voice_lufs"),
                                framings=framings, punches=punches, mascot=mascot,
                                music_skip=float(pulse.get("skip") or 0),
                                tracks=staged.tracks if staged.report else None)
            proc = subprocess.run(cmd, cwd=str(project_root), capture_output=True, text=True,
                                  encoding="utf-8", errors="replace", check=False)
            if proc.returncode == 0 and part.exists() and part.stat().st_size > 0:
                used = enc
                break
            last_err = (proc.stderr or f"ffmpeg exit {proc.returncode}").strip()[:400]
            part.unlink(missing_ok=True)
    if not used:
        return h.AdapterResult(ok=False, error_code="INVALID_MEDIA", error_reason=f"помилка FFmpeg: {last_err}")

    with suppress(OSError, ValueError, RuntimeError):  # a look for a person, never a reason to lose the video
        seen["covers"] = covers(boxes, scenes, framings, staged.report, project_root)
    video = h.atomic_finalize(part, workdir / "video.mp4")
    cover_part = workdir / "cover.part.jpg"
    subprocess.run(["ffmpeg", "-y", "-hide_banner", "-loglevel", "error", "-ss", f"{min(1.0, total * 0.2):.2f}",
                    "-i", str(video), "-frames:v", "1", "-q:v", "2", str(cover_part)],
                   cwd=str(project_root), capture_output=True, check=False)
    if cover_part.exists() and overlay_png is not None:
        apply_cover_sticker(cover_part, overlay_png)
    cover = str(h.atomic_finalize(cover_part, workdir / "cover.jpg")) if cover_part.exists() else None
    dur, err = h.probe_input(str(video))
    h.emit_step(req, "DONE", 100, f"multi_scene готово ({used}, {len(scenes)} сцен)", artifact_path=str(video))
    return h.AdapterResult(ok=True, data={"video_path": str(video), "cover_path": cover, "subs_path": str(subs),
                                          "encoder_used": used, "overlays_ms": placed, "captions": seen,
                                          "punch_ins": sum(map(len, punches)),
                                          "music_bpm": pulse.get("bpm", 0), "cuts_on_beat": beats.on_beat(beats.cut_times(scenes), pulse.get("beats", [])),
                                          "scene_ms": [int(s["duration_ms"]) for s in scenes],
                                          "mascot": mascot is not None or bool(staged.tracks), "mascot_problem": mascot_problem,
                                          **({"stage": staged.report} if staged.report else {}),
                                          "duration_sec": round(dur, 3) if not err and dur > 0 else round(total, 3)})
