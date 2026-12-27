"""Scene detection, 2–5 s shot cutting (no audio) and numbered contact sheets for Vision tagging."""

from __future__ import annotations

import math
import shutil
import subprocess
import tempfile
from pathlib import Path

from protocol import atomic_finalize


def ffmpeg(args: list[str], cwd: Path | None = None) -> subprocess.CompletedProcess[str]:
    return subprocess.run(
        ["ffmpeg", "-y", "-hide_banner", "-loglevel", "error", *args],
        cwd=str(cwd) if cwd else None,
        capture_output=True,
        text=True,
        encoding="utf-8",
        errors="replace",
        check=False,
    )


def probe_duration(path: Path) -> float:
    proc = subprocess.run(
        ["ffprobe", "-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0", str(path)],
        capture_output=True,
        text=True,
        check=False,
    )
    try:
        return float(proc.stdout.strip())
    except ValueError:
        return 0.0


def detect_scenes(path: Path, threshold: float = 27.0) -> list[tuple[float, float]]:
    """PySceneDetect content cuts; an uncut clip yields []."""
    from scenedetect import ContentDetector, detect

    scenes = detect(str(path), ContentDetector(threshold=threshold), show_progress=False)
    return [(_secs(a), _secs(b)) for a, b in scenes]


def _secs(tc: object) -> float:
    """FrameTimecode.seconds (scenedetect 0.7+) with get_seconds() fallback for 0.6.x."""
    value = getattr(tc, "seconds", None)
    return float(value) if value is not None else float(tc.get_seconds())  # type: ignore[attr-defined]


def plan_shots(
    scenes: list[tuple[float, float]],
    duration: float,
    skip_head: float,
    skip_tail: float,
    shot_min: float,
    shot_max: float,
    cap: int,
    edge_trim: float = 0.15,
    min_scene_sec: float | None = None,
) -> list[tuple[float, float]]:
    """Split scenes into (start, length) shots of shot_min..shot_max seconds.

    Intro/outro (skip_head/skip_tail) is dropped, scene edges are trimmed to avoid transition frames,
    and at most ``cap`` shots are kept, sampled evenly across the video.
    """
    lo, hi = skip_head, duration - skip_tail
    if hi - lo < shot_min:  # short clip: keep its middle instead of nothing
        lo, hi = 0.0, duration
    # The legacy adapter had no Studio minimum and fell back to the full clip.
    # An explicit minimum must not turn filtered cuts back into one long scene.
    minimum = 1.5 if min_scene_sec is None else min_scene_sec
    spans = [(s, e) for s, e in (scenes or [(0.0, duration)]) if e - s >= minimum]
    if not spans and min_scene_sec is None:
        spans = [(0.0, duration)]
    pieces: list[tuple[float, float]] = []
    for s, e in spans:
        start, end = max(s + edge_trim, lo), min(e - edge_trim, hi)
        t = start
        while end - t >= shot_min:
            length = min(shot_max, end - t)
            pieces.append((round(t, 3), round(length, 3)))
            t += length
    if cap > 0 and len(pieces) > cap:
        step = len(pieces) / cap
        pieces = [pieces[math.floor(i * step)] for i in range(cap)]
    return pieces


def cut_shot(src: Path, start: float, length: float, out_mp4: Path, thumb: Path) -> bool:
    """Cut one silent shot (-an) normalised to <=1080p H.264 + a 320px thumbnail."""
    part = out_mp4.with_suffix(".part.mp4")
    proc = ffmpeg(
        [
            "-ss",
            f"{start:.3f}",
            "-i",
            str(src),
            "-t",
            f"{length:.3f}",
            "-an",
            "-vf",
            "scale=-2:'min(1080,ih)',fps=30",
            "-c:v",
            "libx264",
            "-preset",
            "veryfast",
            "-crf",
            "20",
            "-pix_fmt",
            "yuv420p",
            "-movflags",
            "+faststart",
            str(part),
        ]
    )
    if proc.returncode != 0 or not part.exists() or part.stat().st_size == 0:
        part.unlink(missing_ok=True)
        return False
    atomic_finalize(part, out_mp4)
    # Decode once and preserve the middle still as the gallery thumbnail.
    first, middle, last = 1, round(length * 15), max(2, round(length * 30) - 3)
    pattern = thumb.with_suffix(".part-%d.jpg")
    pick = f"select='eq(n,{first})+eq(n,{middle})+eq(n,{last})',scale=384:-2"
    t = ffmpeg(["-i", str(out_mp4), "-vf", pick, "-fps_mode", "vfr", "-frames:v", "3",
                "-q:v", "3", str(pattern)])
    parts = [thumb.with_suffix(f".part-{n}.jpg") for n in (1, 2, 3)]
    if t.returncode != 0 or not all(p.is_file() and p.stat().st_size for p in parts):
        for p in parts:
            p.unlink(missing_ok=True)
        out_mp4.unlink(missing_ok=True)
        return False
    for part, target in zip(parts, samples(thumb), strict=True):
        atomic_finalize(part, target)
    return True


def still_clip(photo: Path, seconds: float, out_mp4: Path) -> bool:
    """Turn one photograph into a silent clip with a slow zoom. The picture itself is not changed."""
    part, frames = out_mp4.with_suffix(".part.mp4"), max(30, round(seconds * 30))
    zoom = (f"scale=2880:1620:force_original_aspect_ratio=increase,crop=2880:1620,"
            f"zoompan=z='1+0.08*on/{frames}':x='(iw-iw/zoom)/2':y='(ih-ih/zoom)/2':d={frames}:s=1920x1080:fps=30")
    proc = ffmpeg(["-i", str(photo), "-vf", zoom, "-frames:v", str(frames), "-an", "-c:v", "libx264", "-preset", "veryfast",
                   "-crf", "20", "-pix_fmt", "yuv420p", str(part)])
    if proc.returncode != 0 or not part.is_file() or not part.stat().st_size:
        part.unlink(missing_ok=True)
        return False
    atomic_finalize(part, out_mp4)
    return True


def samples(thumb: Path) -> tuple[Path, Path, Path]:
    return thumb.with_suffix(".first.jpg"), thumb, thumb.with_suffix(".last.jpg")


def build_sheet(thumbs: list[Path], first_n: int, out: Path, project_root: Path, font_rel: str | None) -> bool:
    """Tile up to 16 thumbnails 4xN, each labelled with its global shot number for Vision."""
    if not thumbs:
        return False
    rows = math.ceil(len(thumbs) / 4)
    label = ""
    if font_rel:
        label = (
            f"drawtext=fontfile='{font_rel}':text='%{{eif\\:n+{first_n}\\:d}}':x=8:y=8:fontsize=34:"
            "fontcolor=yellow:box=1:boxcolor=black@0.65:boxborderw=6,"
        )
    with tempfile.TemporaryDirectory(dir=out.parent) as tmp:
        for j, th in enumerate(thumbs):
            shutil.copyfile(th, Path(tmp) / f"f{j:02d}.jpg")
        vf = (
            f"scale=384:216:force_original_aspect_ratio=decrease,pad=384:264:(ow-iw)/2:oh-ih,{label}"
            f"tile=4x{rows}:nb_frames={len(thumbs)}:padding=4:color=black"
        )
        part = out.with_suffix(".part.jpg")
        proc = ffmpeg(
            [
                "-framerate",
                "1",
                "-i",
                str(Path(tmp) / "f%02d.jpg"),
                "-vf",
                vf,
                "-frames:v",
                "1",
                "-q:v",
                "3",
                str(part),
            ],
            cwd=project_root,
        )
        if proc.returncode != 0 or not part.exists():
            part.unlink(missing_ok=True)
            return False
    atomic_finalize(part, out)
    return True


def first_font(project_root: Path) -> str | None:
    """Relative font path (cwd = project root avoids Windows 'C\\:' escaping inside drawtext)."""
    fonts = sorted((project_root / "data" / "assets" / "fonts").glob("*.ttf"))
    return fonts[0].relative_to(project_root).as_posix() if fonts else None
