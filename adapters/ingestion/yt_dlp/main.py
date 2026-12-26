from __future__ import annotations

import json
import os
import shlex
import shutil
import subprocess
import sys
from datetime import UTC, datetime
from pathlib import Path
from typing import Any, Literal

from pydantic import BaseModel, ConfigDict, Field, ValidationError

AdapterErrorCode = Literal[
    "INVALID_MEDIA",
    "NEEDS_HUMAN",
    "PROXY_DOWN",
    "EXTRACTOR_OUTDATED",
    "TRANSIENT_ERROR",
]
PROXY_ENV_KEYS = ("HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy")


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
    stage: Literal["ingestion", "mutator", "renderer", "publisher", "analytics"] = "ingestion"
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
    entity_type: Literal["source", "clip"] = "source",
    entity_id: str | None = None,
    artifact_path: str | None = None,
) -> None:
    emit(
        PipelineEvent(
            job_id=req.job_id,
            entity_type=entity_type,
            entity_id=entity_id or req.job_id,
            brand_id=req.brand_id,
            status=status,
            progress_pct=pct,
            step_label=label,
            artifact_path=artifact_path,
        )
    )


def direct_env() -> dict[str, str]:
    env = dict(os.environ)
    for k in PROXY_ENV_KEYS:
        env.pop(k, None)
    return env


def resolve_pot_url(payload: dict[str, Any] | None = None) -> str:
    raw = (payload or {}).get("pot_provider_url") or os.environ.get("YTDLP_POT_PROVIDER_URL", "")
    return str(raw).strip()


def _exec_ytdlp(args: list[str], proxy: str = "") -> subprocess.CompletedProcess[str]:
    runtime = ["--js-runtimes", "node"] if shutil.which("node") else []
    # yt-dlp consumes --config-locations - from stdin. Never put credentials in argv.
    if proxy:
        if any(ch in proxy for ch in "\r\n\x00") or not proxy.startswith(("http://", "https://", "socks5://")):
            raise ValueError("invalid proxy")
        cmd = ["yt-dlp", "--config-locations", "-", "--ignore-config", "--no-playlist", *runtime, *args]
        return subprocess.run(cmd, input=f"--proxy {shlex.quote(proxy)}\n", env=direct_env(), capture_output=True,
                              text=True, encoding="utf-8", errors="replace", check=False)
    cmd = ["yt-dlp", "--ignore-config", "--proxy", "", "--no-playlist", *runtime, *args]
    return subprocess.run(cmd, env=direct_env(), capture_output=True, text=True, check=False)


def run_ytdlp(args: list[str], proxy: str = "", pot_url: str = "") -> subprocess.CompletedProcess[str]:
    pot = pot_url.strip()
    if pot:
        pot_args = ["--extractor-args", f"youtubepot-bgutilhttp:base_url={pot}", *args]
        proc = _exec_ytdlp(pot_args, proxy=proxy)
        if proc.returncode == 0:
            return proc
    return _exec_ytdlp(args, proxy=proxy)


def classify_ytdlp_error(stderr: str) -> AdapterErrorCode:
    low = stderr.lower()
    if any(t in low for t in ("unsupported url", "sign in", "nsig", "signature", "unable to extract", "http error 403")):
        return "EXTRACTOR_OUTDATED"
    if any(t in low for t in ("timed out", "temporary failure", "http error 429", "http error 5", "connection", "network")):
        return "TRANSIENT_ERROR"
    return "INVALID_MEDIA"


def has_audio_stream(meta: dict[str, Any]) -> bool:
    """True if any audio-bearing format exists.

    YouTube DASH keeps audio in a separate format: the top-level ``acodec`` may be missing or
    ``none`` while ``requested_formats`` / ``formats`` contain an audio-only stream.
    """
    if meta.get("acodec") not in (None, "", "none"):
        return True
    candidates = [*(meta.get("requested_formats") or []), *(meta.get("formats") or [])]
    return any(isinstance(f, dict) and f.get("acodec") not in (None, "", "none") for f in candidates)


def atomic_finalize(part_path: Path, final_path: Path) -> Path:
    if not part_path.exists() or part_path.stat().st_size == 0:
        raise FileNotFoundError(f"очікуваний тимчасовий файл порожній або відсутній: {part_path}")
    with part_path.open("r+b") as fh:
        fh.flush()
        os.fsync(fh.fileno())
    os.replace(part_path, final_path)
    return final_path


def find_audio_part(workdir: Path) -> Path:
    matches = sorted(workdir.glob("audio.*.part"), key=lambda p: p.stat().st_mtime, reverse=True)
    if not matches:
        raise FileNotFoundError(f"yt-dlp не створив audio.*.part у {workdir}")
    return matches[0]


def fail_from_proc(proc: subprocess.CompletedProcess[str], fallback: str) -> AdapterResult:
    raw = proc.stderr or proc.stdout
    return AdapterResult(ok=False, error_code=classify_ytdlp_error(raw), error_reason=(raw or fallback).strip()[:400])


def handle_ingest(req: AdapterRequest, workdir: Path) -> AdapterResult:
    url = str(req.payload.get("url", "")).strip()
    if not url:
        return AdapterResult(ok=False, error_code="INVALID_MEDIA", error_reason="відсутній payload.url")

    max_height = int(req.payload.get("max_height", 1080))
    max_minutes = int(req.payload.get("max_source_minutes", 45))
    audio_threshold = int(req.payload.get("audio_first_threshold_sec", 180))
    pot_url = resolve_pot_url(req.payload)

    emit_step(req, "RUNNING", 10, "отримання метаданих yt-dlp")
    meta_proc = run_ytdlp(["--dump-json", url], pot_url=pot_url)
    if meta_proc.returncode != 0:
        return fail_from_proc(meta_proc, "yt-dlp --dump-json failed")
    try:
        meta = json.loads(meta_proc.stdout)
    except json.JSONDecodeError as exc:
        return AdapterResult(ok=False, error_code="INVALID_MEDIA", error_reason=f"некоректний JSON метаданих: {exc}")

    duration = meta.get("duration")
    if meta.get("is_live") is True or meta.get("live_status") in {"is_live", "is_upcoming"} or not isinstance(duration, (int, float)) or duration <= 0:
        return AdapterResult(ok=False, error_code="INVALID_MEDIA", error_reason="стріми або відео без тривалості відхилено")
    if max_minutes > 0 and duration > max_minutes * 60:  # 0 = no limit
        return AdapterResult(ok=False, error_code="INVALID_MEDIA", error_reason=f"UNSUPPORTED_DURATION: тривалість {duration:.0f}s > {max_minutes} хв")
    if not has_audio_stream(meta):
        return AdapterResult(ok=False, error_code="INVALID_MEDIA", error_reason="у донора відсутня аудіодоріжка (acodec=none)")

    audio_first = duration > audio_threshold
    audio_path: str | None = None
    media_path: str | None = None
    probe_path: str | None = None

    emit_step(req, "RUNNING", 40, "завантаження аудіо (audio-first)" if audio_first else "завантаження відео <= 1080p")
    if audio_first:
        dl_proc = run_ytdlp(["-f", "ba", "-o", str(workdir / "audio.%(ext)s.part"), url], pot_url=pot_url)
        if dl_proc.returncode != 0:
            return fail_from_proc(dl_proc, "помилка завантаження аудіо")
        part_audio = find_audio_part(workdir)
        audio_path = str(atomic_finalize(part_audio, workdir / part_audio.name[:-len(".part")]))

        start_s, end_s = (10, 13) if duration >= 15 else (0, max(1, int(duration)))
        probe_part = workdir / "probe.part.mp4"
        probe_proc = run_ytdlp([
            "--download-sections", f"*{start_s}-{end_s}",
            "-f", "bv*[height<=360]/b[height<=360]", "--merge-output-format", "mp4",
            "-o", str(probe_part), url,
        ], pot_url=pot_url)
        if probe_proc.returncode == 0 and probe_part.exists() and probe_part.stat().st_size > 0:
            probe_path = str(atomic_finalize(probe_part, workdir / "probe.mp4"))
    else:
        fmt = f"bv*[height<={max_height}]+ba/b[height<={max_height}]"
        vid_part = workdir / "source.part.mp4"
        dl_proc = run_ytdlp(["-f", fmt, "--merge-output-format", "mp4", "-o", str(vid_part), url], pot_url=pot_url)
        if dl_proc.returncode != 0:
            return fail_from_proc(dl_proc, "помилка завантаження відео")
        media_path = str(atomic_finalize(vid_part, workdir / "source.mp4"))

    emit_step(req, "DONE", 100, "інгест донора завершено", artifact_path=audio_path or media_path)
    return AdapterResult(
        ok=True,
        data={
            "title": str(meta.get("title") or ""),
            "duration_sec": float(duration),
            "width": int(meta.get("width") or 0),
            "height": int(meta.get("height") or 0),
            "audio_first": audio_first,
            "audio_path": audio_path,
            "media_path": media_path,
            "probe_path": probe_path,
        },
    )


def section_bounds_ms(payload: dict[str, Any]) -> tuple[int, int]:
    """Source-timeline [start, end] of the downloaded section: the clip widened by pad_ms.

    The Go core sends pad_ms and computes the same start (max(0, start_ms - pad_ms)) to align the
    renderer's trim and subtitle offset with the cut file, so the two sides can never drift.
    """
    pad_ms = max(0, int(payload.get("pad_ms", 1000)))
    start_ms = int(payload.get("start_ms", 0))
    end_ms = int(payload.get("end_ms", 0))
    return max(0, start_ms - pad_ms), end_ms + pad_ms


def handle_cut_section(req: AdapterRequest, workdir: Path) -> AdapterResult:
    url = str(req.payload.get("url", "")).strip()
    if not url:
        return AdapterResult(ok=False, error_code="INVALID_MEDIA", error_reason="відсутній payload.url")

    max_height = int(req.payload.get("max_height", 1080))
    if int(req.payload.get("end_ms", 0)) <= int(req.payload.get("start_ms", 0)):
        return AdapterResult(
            ok=False, error_code="INVALID_MEDIA", error_reason="некоректний діапазон start_ms/end_ms"
        )
    sec_start_ms, sec_end_ms = section_bounds_ms(req.payload)
    pot_url = resolve_pot_url(req.payload)

    clip_part = workdir / "clip.part.mp4"
    fmt = f"bv*[height<={max_height}]+ba/b[height<={max_height}]"
    section = f"*{sec_start_ms / 1000:.3f}-{sec_end_ms / 1000:.3f}"
    proc = run_ytdlp(
        [
            "--download-sections", section, "--force-keyframes-at-cuts",
            "-f", fmt, "--merge-output-format", "mp4", "-o", str(clip_part), url,
        ],
        pot_url=pot_url,
    )  # fmt: skip
    if proc.returncode != 0:
        return fail_from_proc(proc, "помилка нарізки секції")

    clip_path = str(atomic_finalize(clip_part, workdir / "clip.mp4"))
    emit_step(
        req,
        "DONE",
        100,
        "вирізано сегмент через yt-dlp",
        entity_type="clip",
        entity_id=str(req.payload.get("clip_id") or req.job_id),
        artifact_path=clip_path,
    )
    return AdapterResult(
        ok=True,
        data={"clip_path": clip_path, "section_start_ms": sec_start_ms, "section_end_ms": sec_end_ms},
    )


def process_request(req: AdapterRequest) -> AdapterResult:
    workdir = Path(req.workdir)
    workdir.mkdir(parents=True, exist_ok=True)
    mode = str(req.payload.get("mode", "ingest"))

    if req.dry_run:
        emit_step(req, "RUNNING", 10, f"dry-run {mode}")
        emit_step(req, "DONE", 100, "dry-run завершено")
        return AdapterResult(ok=True, data={"dry_run": True, "mode": mode, "url": req.payload.get("url")})

    if mode in ("metrics", "channel"):
        from growth import extract

        try:
            proxy = str(req.payload.get("proxy") or "")
            pot_url = resolve_pot_url(req.payload)
            result = extract(mode, str(req.payload["url"]), lambda args: run_ytdlp(args, proxy, pot_url=pot_url))
            return AdapterResult(ok=True, data=result)
        except (ValueError, KeyError, TypeError, AttributeError, OSError):
            return AdapterResult(ok=False, error_code="TRANSIENT_ERROR", error_reason="metadata unavailable")
    if mode == "cut_section":
        return handle_cut_section(req, workdir)
    return handle_ingest(req, workdir)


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
    except (ValidationError, OSError, ValueError, RuntimeError):
        emit(AdapterResult(ok=False, error_code="TRANSIENT_ERROR", error_reason="adapter input or runtime error"))
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
