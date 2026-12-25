from __future__ import annotations

import json
import os
import subprocess
import sys
import threading
from datetime import UTC, datetime
from pathlib import Path
from typing import Any, Literal

from faster_whisper import WhisperModel
from pydantic import BaseModel, ConfigDict, Field, ValidationError

from progress import Heartbeat, collect_segments

AdapterErrorCode = Literal[
    "INVALID_MEDIA",
    "NEEDS_HUMAN",
    "PROXY_DOWN",
    "EXTRACTOR_OUTDATED",
    "TRANSIENT_ERROR",
]


class AdapterRequestItem(BaseModel):
    model_config = ConfigDict(extra="forbid")
    item_id: str = Field(min_length=1)
    payload: dict[str, Any] = Field(default_factory=dict)


class AdapterRequest(BaseModel):
    model_config = ConfigDict(extra="forbid")
    job_id: str = Field(min_length=1)
    stage: Literal["ingestion", "mutator", "renderer", "publisher", "analytics"]
    schema_version: str = Field(min_length=1)
    workdir: str = Field(min_length=1)
    brand_id: str | None = None
    payload: dict[str, Any] = Field(default_factory=dict)
    items: list[AdapterRequestItem] | None = None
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


class AdapterItemResult(BaseModel):
    model_config = ConfigDict(extra="forbid")
    item_id: str = Field(min_length=1)
    ok: bool
    data: dict[str, Any] | None = None
    error_code: AdapterErrorCode | None = None
    error_reason: str | None = None


class AdapterResult(BaseModel):
    model_config = ConfigDict(extra="forbid")
    type: Literal["result"] = "result"
    ok: bool
    data: dict[str, Any] | None = None
    items: list[AdapterItemResult] | None = None
    error_code: AdapterErrorCode | None = None
    error_reason: str | None = None


_EMIT_LOCK = threading.Lock()


def emit(model: BaseModel) -> None:
    """Thread-safe JSONL line (the heartbeat thread and the main loop both write to stdout)."""
    line = model.model_dump_json(exclude_none=True)
    with _EMIT_LOCK:
        print(line, flush=True)


def atomic_write_json(dest_path: Path, data: dict[str, Any]) -> Path:
    dest_path.parent.mkdir(parents=True, exist_ok=True)
    part_path = Path(f"{dest_path}.part")
    raw = json.dumps(data, ensure_ascii=False, indent=2).encode("utf-8")
    with part_path.open("wb") as fh:
        fh.write(raw)
        fh.flush()
        os.fsync(fh.fileno())
    os.replace(part_path, dest_path)
    return dest_path


def resolve_device_and_compute(payload: dict[str, Any]) -> tuple[str, str]:
    raw_dev = str(payload.get("device") or os.environ.get("FACTORY_EFFECTIVE_DEVICE") or "cpu").strip().lower()
    if raw_dev == "cuda":
        return "cuda", str(payload.get("compute_type") or "float16")
    return "cpu", str(payload.get("compute_type") or "int8")


def load_whisper_model(model_name: str, device: str, compute_type: str) -> tuple[WhisperModel, str]:
    try:
        return WhisperModel(model_name, device=device, compute_type=compute_type), device
    except RuntimeError:
        if device == "cuda":
            return WhisperModel(model_name, device="cpu", compute_type="int8"), "cpu"
        raise


def process_request(req: AdapterRequest) -> AdapterResult:
    workdir = Path(req.workdir)
    workdir.mkdir(parents=True, exist_ok=True)

    items = req.items or [AdapterRequestItem(item_id=req.job_id, payload=req.payload)]
    total = max(1, len(items))

    if req.dry_run:
        dry_results: list[AdapterItemResult] = []
        for idx, it in enumerate(items, start=1):
            out_path = Path(str(it.payload.get("output_path") or workdir / f"{it.item_id}.transcript.json"))
            pct = round(idx * 100.0 / total, 1)
            emit(PipelineEvent(
                job_id=req.job_id,
                item_id=it.item_id,
                entity_type="source",
                entity_id=str(it.payload.get("source_id") or it.item_id),
                brand_id=req.brand_id,
                status="DONE",
                progress_pct=pct,
                step_label="dry-run транскрипція",
                artifact_path=str(out_path),
            ))
            dry_results.append(AdapterItemResult(item_id=it.item_id, ok=True, data={"dry_run": True, "transcript_path": str(out_path)}))
        return AdapterResult(ok=True, items=dry_results)

    if req.payload.get("backend") == "whisper_cpp_vulkan":
        import whisper_cpp

        project_root = Path(str(req.payload.get("project_root") or Path(__file__).resolve().parents[3]))
        try:
            binary = whisper_cpp.resolve_binary(req.payload, project_root)
            model_path = whisper_cpp.resolve_model(req.payload, project_root)
        except (FileNotFoundError, ValueError, OSError) as exc:
            return AdapterResult(ok=False, error_code="TRANSIENT_ERROR", error_reason=str(exc))

        vk_results: list[AdapterItemResult] = []
        for idx, it in enumerate(items, start=1):
            pct = round(idx * 100.0 / total, 1)
            audio_path = str(it.payload.get("audio_path") or req.payload.get("audio_path") or "").strip()
            out_path = Path(str(it.payload.get("output_path") or workdir / f"{it.item_id}.transcript.json"))
            entity_id = str(it.payload.get("source_id") or it.item_id)
            lang_hint = it.payload.get("language") or req.payload.get("language")
            if not audio_path or not Path(audio_path).is_file():
                reason = f"відсутній або порожній аудіофайл: {audio_path}"
                vk_results.append(AdapterItemResult(item_id=it.item_id, ok=False, error_code="INVALID_MEDIA", error_reason=reason))
                continue
            try:
                transcript = whisper_cpp.transcribe_file(binary, model_path, Path(audio_path), workdir, it.item_id, lang_hint)
            except (OSError, ValueError, RuntimeError, subprocess.SubprocessError) as exc:
                return AdapterResult(ok=False, error_code="TRANSIENT_ERROR", error_reason=str(exc))
            final_path = atomic_write_json(out_path, transcript)
            emit(PipelineEvent(
                job_id=req.job_id, item_id=it.item_id, entity_type="source", entity_id=entity_id,
                brand_id=req.brand_id, status="DONE", progress_pct=pct,
                step_label="транскрипцію завершено (vulkan)", artifact_path=str(final_path),
            ))
            vk_results.append(AdapterItemResult(
                item_id=it.item_id, ok=True,
                data={"transcript_path": str(final_path), "language": transcript["language"],
                      "duration_sec": transcript["duration_sec"], "segment_count": len(transcript["segments"])},
            ))
        return AdapterResult(ok=True, items=vk_results)

    model_name = str(req.payload.get("model") or "small")
    device, compute_type = resolve_device_and_compute(req.payload)
    beam_size = int(req.payload.get("beam_size", 5))
    vad_filter = bool(req.payload.get("vad_filter", True))
    progress_interval = min(10.0, max(5.0, float(req.payload.get("progress_interval_sec", 8.0))))

    emit(PipelineEvent(
        job_id=req.job_id,
        entity_type="source",
        entity_id=req.job_id,
        brand_id=req.brand_id,
        status="RUNNING",
        progress_pct=5,
        step_label=f"завантаження моделі {model_name} ({device}/{compute_type})",
    ))
    model, effective_device = load_whisper_model(model_name, device, compute_type)

    results: list[AdapterItemResult] = []
    for idx, it in enumerate(items, start=1):
        pct = round(idx * 100.0 / total, 1)
        audio_path = str(it.payload.get("audio_path") or req.payload.get("audio_path") or "").strip()
        out_path = Path(str(it.payload.get("output_path") or workdir / f"{it.item_id}.transcript.json"))
        entity_id = str(it.payload.get("source_id") or it.item_id)

        if not audio_path or not Path(audio_path).is_file() or Path(audio_path).stat().st_size == 0:
            reason = f"відсутній або порожній аудіофайл: {audio_path}"
            emit(PipelineEvent(
                job_id=req.job_id,
                item_id=it.item_id,
                entity_type="source",
                entity_id=entity_id,
                brand_id=req.brand_id,
                status="FAILED",
                progress_pct=pct,
                step_label=reason,
            ))
            results.append(AdapterItemResult(item_id=it.item_id, ok=False, error_code="INVALID_MEDIA", error_reason=reason))
            continue

        lang_hint = it.payload.get("language") or req.payload.get("language")

        def send(pct: float, label: str, _item: str = it.item_id, _entity: str = entity_id) -> None:
            emit(PipelineEvent(job_id=req.job_id, item_id=_item, entity_type="source", entity_id=_entity,
                               brand_id=req.brand_id, status="RUNNING", progress_pct=pct,
                               step_label=f"{label} ({effective_device})"))

        try:
            with Heartbeat(send, interval=progress_interval) as hb:
                segs_iter, info = model.transcribe(
                    audio_path,
                    language=lang_hint,
                    beam_size=beam_size,
                    word_timestamps=True,
                    vad_filter=vad_filter,
                )
                segments = collect_segments(segs_iter, float(getattr(info, "duration", 0.0) or 0.0), hb)
        except (OSError, ValueError, RuntimeError) as exc:
            reason = f"помилка транскрипції: {exc}"
            results.append(AdapterItemResult(item_id=it.item_id, ok=False, error_code="INVALID_MEDIA", error_reason=reason))
            continue

        transcript = {
            "language": str(getattr(info, "language", "") or ""),
            "language_probability": float(getattr(info, "language_probability", 0.0)),
            "duration_sec": float(getattr(info, "duration", 0.0)),
            "device": effective_device,
            "segments": segments,
        }
        final_path = atomic_write_json(out_path, transcript)
        emit(PipelineEvent(
            job_id=req.job_id,
            item_id=it.item_id,
            entity_type="source",
            entity_id=entity_id,
            brand_id=req.brand_id,
            status="DONE",
            progress_pct=pct,
            step_label="транскрипцію завершено",
            artifact_path=str(final_path),
        ))
        results.append(
            AdapterItemResult(
                item_id=it.item_id,
                ok=True,
                data={
                    "transcript_path": str(final_path),
                    "language": transcript["language"],
                    "duration_sec": transcript["duration_sec"],
                    "segment_count": len(segments),
                },
            )
        )

    return AdapterResult(ok=True, items=results)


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
