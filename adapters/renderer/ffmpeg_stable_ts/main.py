from __future__ import annotations

import json
import os
import shutil
import subprocess
import sys
from datetime import UTC, datetime
from pathlib import Path
from types import SimpleNamespace
from typing import Any, Literal

from pydantic import BaseModel, ConfigDict, Field, ValidationError

import artset
import donor_frame
import finalcheck
import multi_scene
import preview
from ass_builder import build_ass
from sub_export import export_editor_subs
from timeline import compute_render_window

AdapterErrorCode = Literal[
    "INVALID_MEDIA",
    "NEEDS_HUMAN",
    "PROXY_DOWN",
    "EXTRACTOR_OUTDATED",
    "TRANSIENT_ERROR",
]
HDR_MARKERS = {"smpte2084", "arib-std-b67", "bt2020"}


class AdapterRequest(BaseModel):
    model_config = ConfigDict(extra="forbid")
    job_id: str = Field(min_length=1)
    stage: Literal["ingestion", "mutator", "renderer", "publisher", "analytics"]
    schema_version: str = Field(min_length=1)
    workdir: str = Field(min_length=1)
    brand_id: str | None = None
    payload: dict[str, Any] = Field(default_factory=dict)
    items: list[dict[str, Any]] | None = None
    dry_run: bool = False


class PipelineEvent(BaseModel):
    model_config = ConfigDict(extra="forbid")
    type: Literal["event"] = "event"
    job_id: str
    node_id: str | None = None
    item_id: str | None = None
    entity_type: Literal["source", "clip", "variant", "publication"] | None = None
    entity_id: str | None = None
    stage: Literal["ingestion", "mutator", "renderer", "publisher", "analytics"] = "renderer"
    brand_id: str | None = None
    status: Literal["IDLE", "RUNNING", "DONE", "NEEDS_HUMAN", "FAILED"]
    progress_pct: float = Field(ge=0, le=100)
    step_label: str
    artifact_path: str | None = None
    timestamp: str = Field(default_factory=lambda: datetime.now(UTC).strftime("%Y-%m-%dT%H:%M:%S.000Z"))


class AdapterResult(BaseModel):
    model_config = ConfigDict(extra="forbid")
    type: Literal["result"] = "result"
    ok: bool
    data: dict[str, Any] | None = None
    error_code: AdapterErrorCode | None = None
    error_reason: str | None = None


def emit(model: BaseModel) -> None:
    print(model.model_dump_json(exclude_none=True), flush=True)


def emit_step(
    req: AdapterRequest,
    status: Literal["IDLE", "RUNNING", "DONE", "NEEDS_HUMAN", "FAILED"],
    pct: float,
    label: str,
    artifact_path: str | None = None,
) -> None:
    emit(
        PipelineEvent(
            job_id=req.job_id,
            entity_type="variant",
            entity_id=str(req.payload.get("variant_id") or req.job_id),
            brand_id=req.brand_id,
            status=status,
            progress_pct=pct,
            step_label=label,
            artifact_path=artifact_path,
        )
    )


def atomic_finalize(part_path: Path, final_path: Path) -> Path:
    if not part_path.exists() or part_path.stat().st_size == 0:
        raise FileNotFoundError(f"порожній або відсутній файл рендера: {part_path}")
    with part_path.open("r+b") as fh:
        fh.flush()
        os.fsync(fh.fileno())
    os.replace(part_path, final_path)
    return final_path


def probe_input(input_video: str) -> tuple[float, str | None]:
    proc = subprocess.run(
        ["ffprobe", "-v", "quiet", "-print_format", "json", "-show_streams", "-show_format", input_video],
        capture_output=True,
        text=True,
        check=False,
    )
    if proc.returncode != 0:
        return 0.0, f"ffprobe не зміг прочитати {input_video}"
    try:
        info = json.loads(proc.stdout)
    except json.JSONDecodeError as exc:
        return 0.0, f"некоректний JSON ffprobe: {exc}"

    has_video, has_audio = False, False
    for st in info.get("streams") or []:
        ctype = st.get("codec_type")
        if ctype == "video":
            has_video = True
            transfer = str(st.get("color_transfer") or "").lower()
            primaries = str(st.get("color_primaries") or "").lower()
            if transfer in HDR_MARKERS or primaries in HDR_MARKERS:
                return 0.0, f"HDR відео ({transfer or primaries}) не підтримується в MVP"
        elif ctype == "audio":
            has_audio = True
    if not has_video or not has_audio:
        return 0.0, "вхідне відео повинно містити відео- та аудіопотік"

    dur = float((info.get("format") or {}).get("duration") or 0.0)
    return dur, None


def resolve_encoders(payload: dict[str, Any]) -> list[str]:
    req_enc = str(payload.get("ffmpeg_encoder") or "auto").strip()
    det_enc = str(payload.get("detected_encoder") or os.environ.get("FACTORY_VIDEO_ENCODER") or "libx264").strip()
    fallback = bool(payload.get("fallback_to_x264", True))

    candidates = [det_enc or "libx264"] if req_enc == "auto" else [req_enc]
    if fallback and "libx264" not in candidates:
        candidates.append("libx264")
    return list(dict.fromkeys(candidates))


def build_filter_complex(layout_mode: str, rel_ass: str, frame: dict[str, Any] | None = None) -> str:
    sub_clause = f"ass=filename='{rel_ass}':fontsdir='data/assets/fonts',eq=brightness=0.01:saturation=1.02[vout]"
    if frame:
        return f"{donor_frame.graph(frame)},{sub_clause}"
    if layout_mode == "center_crop":
        return f"[0:v]scale=1080:1920:force_original_aspect_ratio=increase,crop=1080:1920,{sub_clause}"
    return (
        "[0:v]scale=1080:1920:force_original_aspect_ratio=increase,crop=1080:1920,boxblur=20:8[bg];"
        "[0:v]scale=1080:1920:force_original_aspect_ratio=decrease[fg];"
        f"[bg][fg]overlay=(W-w)/2:(H-h)/2,{sub_clause}"
    )


def render_with_fallback(
    input_video: str,
    workdir: Path,
    project_root: Path,
    rel_ass: str,
    payload: dict[str, Any],
    encoders: list[str],
    trim_args: list[str],
    frame: dict[str, Any] | None = None,
) -> tuple[Path | None, str, str]:
    layout_mode = str(payload.get("layout_mode") or "blur_fill")
    vfilter = build_filter_complex(layout_mode, rel_ass, frame)
    video_part = workdir / "video.part.mp4"
    panel = ["-i", str(donor_frame.background(workdir, frame))] if frame and frame["layout"] == "panel" else []

    last_err = ""
    for enc in encoders:
        enc_args = ["-c:v", enc, "-preset", "veryfast", "-crf", "22"] if enc == "libx264" else ["-c:v", enc, "-b:v", "4M"]
        cmd = [
            "ffmpeg", "-y", "-hide_banner", "-loglevel", "error",
            *trim_args,
            "-i", input_video,
            *panel,
            "-filter_complex", vfilter,
            "-map", "[vout]",
            "-map", "0:a:0",
            "-af", "loudnorm=I=-14:TP=-1.0:LRA=11",
            "-fps_mode", "cfr", "-r", "30", "-pix_fmt", "yuv420p",
            *enc_args,
            "-c:a", "aac", "-b:a", "192k", "-ar", "48000",
            "-movflags", "+faststart",
            str(video_part),
        ]
        proc = subprocess.run(cmd, cwd=str(project_root), capture_output=True, text=True, check=False)
        if proc.returncode == 0 and video_part.exists() and video_part.stat().st_size > 0:
            return video_part, enc, ""
        last_err = (proc.stderr or proc.stdout or f"ffmpeg exit {proc.returncode}").strip()[:400]
        if video_part.exists():
            video_part.unlink(missing_ok=True)
    return None, "", last_err


def process_request(req: AdapterRequest) -> AdapterResult:
    workdir = Path(req.workdir)
    workdir.mkdir(parents=True, exist_ok=True)

    if req.dry_run:
        emit_step(req, "RUNNING", 10, "dry-run 9:16 рендер")
        emit_step(req, "DONE", 100, "dry-run рендер завершено", artifact_path=str(workdir / "video.mp4"))
        return AdapterResult(ok=True, data={"dry_run": True, "video_path": str(workdir / "video.mp4")})

    if req.payload.get("mode") == "multi_scene":  # Topic Autopilot montage
        root = Path(str(req.payload.get("project_root") or Path(__file__).resolve().parents[3])).resolve()
        helpers = SimpleNamespace(AdapterResult=AdapterResult, emit_step=emit_step,
                                  atomic_finalize=atomic_finalize, probe_input=probe_input)
        return multi_scene.render(req, workdir, root, resolve_encoders(req.payload), helpers)
    if req.payload.get("mode") == "final_check":  # the finished file against its plan
        root = Path(str(req.payload.get("project_root") or Path(__file__).resolve().parents[3])).resolve()
        return finalcheck.check(req, workdir, root, SimpleNamespace(AdapterResult=AdapterResult, emit_step=emit_step))
    if req.payload.get("mode") == "art_set":  # layers of a character from chosen drawings
        return artset.make(req, workdir, AdapterResult)
    if req.payload.get("mode") == "captions":
        return preview.measure_captions(req, SimpleNamespace(AdapterResult=AdapterResult))
    if req.payload.get("mode") == "scene_frame":  # one frame for the studio
        return preview.render_frame(req, workdir, Path(str(req.payload.get("project_root") or Path(__file__).resolve().parents[3])),
                                    SimpleNamespace(AdapterResult=AdapterResult, atomic_finalize=atomic_finalize))

    input_video = str(req.payload.get("input_video") or "").strip()
    if not input_video or not Path(input_video).is_file():
        return AdapterResult(ok=False, error_code="INVALID_MEDIA", error_reason=f"вхідне відео не знайдено: {input_video}")

    project_root = Path(str(req.payload.get("project_root") or Path(__file__).resolve().parents[3])).resolve()
    emit_step(req, "RUNNING", 10, "перевірка HDR та потоків")
    probed_dur, probe_err = probe_input(input_video)
    if probe_err:
        return AdapterResult(ok=False, error_code="INVALID_MEDIA", error_reason=probe_err)

    transcript = req.payload.get("transcript") or {}
    if not transcript and req.payload.get("transcript_path"):
        transcript = json.loads(Path(str(req.payload["transcript_path"])).read_text(encoding="utf-8"))

    trim_args, sub_offset_ms, clip_dur = compute_render_window(req.payload, probed_dur)

    style = req.payload.get("sub_style") if isinstance(req.payload.get("sub_style"), dict) else None
    placed: dict[str, Any] = {"layout": str(req.payload.get("layout_mode") or "blur_fill")}
    frame: dict[str, Any] | None = None
    if not req.payload.get("layout_mode"):  # an explicit layout is a decision, not a question
        try:
            from_sec = float(trim_args[trim_args.index("-ss") + 1]) if "-ss" in trim_args else 0.0
            placed = frame = donor_frame.plan(Path(input_video), from_sec, clip_dur, style, project_root)
        except Exception as exc:  # noqa: BLE001 — the long-standing frame stays the spare route
            placed["problem"] = str(exc)[:200]
    seen: dict[str, Any] = {}
    ass_content = build_ass(
        transcript,
        sub_offset_ms,
        clip_dur,
        hook_text=str(req.payload.get("hook_text") or ""),
        font_family=str(req.payload.get("font_family") or "Montserrat"),
        style=style,
        seen=seen,
    )
    subs_path = workdir / "subs.ass"
    subs_path.write_text(ass_content, encoding="utf-8")
    exported_subs: dict[str, str] = {}
    try:
        exported_subs = export_editor_subs(subs_path)
    except Exception:  # noqa: BLE001 — best-effort editor export must never fail render
        exported_subs = {}

    staged_ass: Path | None = None
    try:
        rel_ass = Path(os.path.relpath(subs_path.resolve(), project_root)).as_posix()
    except ValueError:
        temp_dir = project_root / "temp"
        temp_dir.mkdir(parents=True, exist_ok=True)
        staged_ass = temp_dir / f"_subs_{req.job_id}.ass"
        staged_ass.write_text(ass_content, encoding="utf-8")
        rel_ass = Path(os.path.relpath(staged_ass.resolve(), project_root)).as_posix()

    emit_step(req, "RUNNING", 35, "рендер 9:16 + субтитри .ass + loudnorm")
    try:
        encoders = resolve_encoders(req.payload)
        part_mp4, used_enc, render_err = render_with_fallback(
            input_video, workdir, project_root, rel_ass, req.payload, encoders, trim_args, frame
        )
    finally:
        if staged_ass and staged_ass.exists():
            staged_ass.unlink(missing_ok=True)

    if part_mp4 is None:
        return AdapterResult(ok=False, error_code="INVALID_MEDIA", error_reason=f"помилка FFmpeg: {render_err}")

    if shutil.which("exiftool"):
        subprocess.run(["exiftool", "-overwrite_original", "-all=", str(part_mp4)], capture_output=True, check=False)

    video_mp4 = atomic_finalize(part_mp4, workdir / "video.mp4")

    cover_part = workdir / "cover.part.jpg"
    cover_ts = min(1.0, clip_dur * 0.2)
    cov_proc = subprocess.run(
        ["ffmpeg", "-y", "-hide_banner", "-loglevel", "error", "-ss", f"{cover_ts:.2f}", "-i", str(video_mp4), "-frames:v", "1", "-q:v", "2", str(cover_part)],
        cwd=str(project_root),
        capture_output=True,
        text=True,
        check=False,
    )
    cover_jpg: str | None = None
    if cov_proc.returncode == 0 and cover_part.exists() and cover_part.stat().st_size > 0:
        cover_jpg = str(atomic_finalize(cover_part, workdir / "cover.jpg"))

    # Report the real length of the rendered file (meta.json/validator), not the requested bounds.
    out_dur, out_err = probe_input(str(video_mp4))
    emit_step(req, "DONE", 100, f"рендер завершено ({used_enc})", artifact_path=str(video_mp4))
    return AdapterResult(
        ok=True,
        data={
            "video_path": str(video_mp4),
            "cover_path": cover_jpg,
            "subs_path": str(subs_path),
            **({"srt_path": exported_subs["srt"], "vtt_path": exported_subs["vtt"]} if exported_subs else {}),
            "encoder_used": used_enc,
            "captions": seen,
            "frame": placed,
            "duration_sec": round(out_dur, 3) if not out_err and out_dur > 0 else round(clip_dur, 3),
        },
    )


def force_utf8_stdio() -> None:
    """Windows pipes default to the ANSI code page; the Go core speaks UTF-8 JSON."""
    for stream in (sys.stdin, sys.stdout, sys.stderr):
        if hasattr(stream, "reconfigure"):
            stream.reconfigure(encoding="utf-8")


def main() -> int:
    force_utf8_stdio()
    try:
        req = AdapterRequest.model_validate_json(sys.stdin.read())
        res = process_request(req)
        emit(res)
        return 0 if res.ok else 1
    except (ValidationError, OSError, ValueError, RuntimeError) as exc:
        emit(AdapterResult(ok=False, error_code="TRANSIENT_ERROR", error_reason=str(exc)))
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
