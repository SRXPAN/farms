"""multi_scene mode (Topic Autopilot): voice-timed montage of silent shots in 9:16.

Each scene is one silent shot looped/trimmed to its narration span, scaled to fill 9:16 with a slow
horizontal pan; karaoke .ass subtitles come from TTS word timestamps; the only audio is the narration
(+ optional ducked background music). Original footage audio never reaches the output.
"""

from __future__ import annotations

import json
import os
import subprocess
from pathlib import Path
from types import SimpleNamespace
from typing import Any

from ass_builder import build_ass

LOUDNORM = "loudnorm=I=-14:TP=-1.0:LRA=11"


def scene_filter(i: int, dur: float, frames: int) -> str:
    """Fill 9:16 (scale 1.1x, crop) and pan left->right on even scenes, right->left on odd ones."""
    pan = f"min(1,t/{dur:.3f})" if i % 2 == 0 else f"max(0,1-t/{dur:.3f})"
    return (f"[{i}:v]scale=1188:2112:force_original_aspect_ratio=increase,crop=1188:2112,"
            f"crop=1080:1920:x='(in_w-out_w)*{pan}':y='(in_h-out_h)/2',setsar=1,fps=30,format=yuv420p,"
            f"trim=end_frame={frames},setpts=PTS-STARTPTS[v{i}]")


def build_command(scenes: list[dict[str, Any]], audio: str, music: str | None, rel_ass: str,
                  enc: str, out: Path) -> list[str]:
    n = len(scenes)
    cmd = ["ffmpeg", "-y", "-hide_banner", "-loglevel", "error"]
    durs = [max(0.4, int(s["duration_ms"]) / 1000.0) for s in scenes]
    for s, d in zip(scenes, durs, strict=True):
        cmd += ["-stream_loop", "-1", "-t", f"{d + 0.25:.3f}", "-i", str(s["shot_path"])]
    cmd += ["-i", audio]
    graph = [scene_filter(i, d, int(scenes[i].get("frames", round(d * 30)))) for i, d in enumerate(durs)]
    graph.append("".join(f"[v{i}]" for i in range(n)) + f"concat=n={n}:v=1:a=0[vcat]")
    graph.append(f"[vcat]ass=filename='{rel_ass}':fontsdir='data/assets/fonts'[vout]")
    if music:
        cmd += ["-stream_loop", "-1", "-i", music]
        graph.append(f"[{n}:a]asplit=2[voice][key]")
        graph.append(f"[{n + 1}:a]volume=0.22[bg]")
        graph.append("[bg][key]sidechaincompress=threshold=0.04:ratio=8:attack=20:release=300[duck]")
        graph.append(f"[voice][duck]amix=inputs=2:duration=first:normalize=0,{LOUDNORM},aresample=48000[aout]")
    else:
        graph.append(f"[{n}:a]{LOUDNORM},aresample=48000[aout]")
    enc_args = ["-c:v", enc, "-preset", "veryfast", "-crf", "21"] if enc == "libx264" else ["-c:v", enc, "-b:v", "5M"]
    cmd += ["-filter_complex", ";".join(graph), "-map", "[vout]", "-map", "[aout]", *enc_args,
            "-fps_mode", "cfr", "-r", "30", "-pix_fmt", "yuv420p", "-c:a", "aac", "-b:a", "192k", "-ar", "48000",
            "-shortest", "-movflags", "+faststart", str(out)]
    return cmd


def words_transcript(words: list[dict[str, Any]]) -> dict[str, Any]:
    if not words:
        return {"segments": []}
    return {"segments": [{"start_ms": words[0]["start_ms"], "end_ms": words[-1]["end_ms"],
                          "text": " ".join(str(w["word"]) for w in words), "words": words}]}


def render(req: Any, workdir: Path, project_root: Path, encoders: list[str], h: SimpleNamespace) -> Any:
    """h carries main.py helpers (AdapterResult, emit_step, atomic_finalize, probe_input)."""
    p = req.payload
    scenes = list(p.get("scenes") or [])
    audio, words_path = str(p.get("audio_path") or ""), str(p.get("words_path") or "")
    music = str(p.get("music_path") or "") or None
    missing = [s.get("shot_path") for s in scenes if not Path(str(s.get("shot_path") or "")).is_file()]
    if not scenes or missing or not Path(audio).is_file() or not Path(words_path).is_file():
        return h.AdapterResult(ok=False, error_code="INVALID_MEDIA",
                               error_reason=f"multi_scene: бракує файлів (scenes={len(scenes)}, missing={missing[:3]})")
    words = json.loads(Path(words_path).read_text(encoding="utf-8"))
    total = sum(int(s["duration_ms"]) for s in scenes) / 1000.0
    ass = build_ass(words_transcript(words), 0, total, hook_text=str(p.get("hook_text") or ""),
                    font_family=str(p.get("font_family") or "Montserrat"))
    subs = workdir / "subs.ass"
    subs.write_text(ass, encoding="utf-8")
    rel_ass = Path(os.path.relpath(subs.resolve(), project_root)).as_posix()

    h.emit_step(req, "RUNNING", 30, f"монтаж {len(scenes)} сцен під голос + караоке-субтитри")
    part = workdir / "video.part.mp4"
    used, last_err = "", ""
    for enc in encoders:
        proc = subprocess.run(build_command(scenes, audio, music, rel_ass, enc, part), cwd=str(project_root),
                              capture_output=True, text=True, encoding="utf-8", errors="replace", check=False)
        if proc.returncode == 0 and part.exists() and part.stat().st_size > 0:
            used = enc
            break
        last_err = (proc.stderr or f"ffmpeg exit {proc.returncode}").strip()[:400]
        part.unlink(missing_ok=True)
    if not used:
        return h.AdapterResult(ok=False, error_code="INVALID_MEDIA", error_reason=f"помилка FFmpeg: {last_err}")

    video = h.atomic_finalize(part, workdir / "video.mp4")
    cover_part = workdir / "cover.part.jpg"
    subprocess.run(["ffmpeg", "-y", "-hide_banner", "-loglevel", "error", "-ss", f"{min(1.0, total * 0.2):.2f}",
                    "-i", str(video), "-frames:v", "1", "-q:v", "2", str(cover_part)],
                   cwd=str(project_root), capture_output=True, check=False)
    cover = str(h.atomic_finalize(cover_part, workdir / "cover.jpg")) if cover_part.exists() else None
    dur, err = h.probe_input(str(video))
    h.emit_step(req, "DONE", 100, f"multi_scene готово ({used}, {len(scenes)} сцен)", artifact_path=str(video))
    return h.AdapterResult(ok=True, data={"video_path": str(video), "cover_path": cover, "subs_path": str(subs),
                                          "encoder_used": used,
                                          "duration_sec": round(dur, 3) if not err and dur > 0 else round(total, 3)})
