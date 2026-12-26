"""semantic_embed adapter: texts[] -> normalized 384-dim float32 CPU embeddings via FastEmbed.

stdin: AdapterRequest JSON. stdout: JSONL PipelineEvents + final AdapterResult.
Zero torch, zero CUDA: runs strictly on ONNX Runtime CPU inside an isolated uv venv.
"""

from __future__ import annotations

import math
import os
import sys
from collections.abc import Callable, Iterable
from datetime import UTC, datetime
from pathlib import Path
from typing import Any, Literal

from pydantic import BaseModel, ConfigDict, Field, ValidationError

import shot_match

DEFAULT_MODEL_ID = "sentence-transformers/paraphrase-multilingual-MiniLM-L12-v2"
MODEL_VERSION = "1"
DEFAULT_DIMS = 384

AdapterErrorCode = Literal["INVALID_MEDIA", "NEEDS_HUMAN", "PROXY_DOWN", "EXTRACTOR_OUTDATED", "TRANSIENT_ERROR"]
Status = Literal["IDLE", "RUNNING", "DONE", "NEEDS_HUMAN", "FAILED"]


class AdapterRequest(BaseModel):
    model_config = ConfigDict(extra="forbid")
    job_id: str = Field(min_length=1)
    stage: Literal["ingestion", "mutator", "renderer", "publisher", "analytics"] = "ingestion"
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
    stage: Literal["ingestion", "mutator", "renderer", "publisher", "analytics"] = "ingestion"
    brand_id: str | None = None
    status: Status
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


def force_utf8_stdio() -> None:
    """Ensure Windows pipes speak UTF-8 JSON instead of ANSI/cp1251."""
    for stream in (sys.stdin, sys.stdout, sys.stderr):
        if hasattr(stream, "reconfigure"):
            stream.reconfigure(encoding="utf-8")


def emit(model: BaseModel) -> None:
    print(model.model_dump_json(exclude_none=True), flush=True)


def emit_step(req: AdapterRequest, status: Status, pct: float, label: str) -> None:
    emit(
        PipelineEvent(
            job_id=req.job_id,
            brand_id=req.brand_id,
            status=status,
            progress_pct=max(0.0, min(100.0, pct)),
            step_label=label,
        )
    )


def default_cache_dir() -> Path:
    return Path(__file__).resolve().parents[3] / "tools" / "models" / "fastembed"


def l2_normalize(raw: Iterable[float]) -> list[float]:
    vec = [float(x) for x in raw]
    norm = math.sqrt(sum(x * x for x in vec))
    if norm <= 0.0 or not math.isfinite(norm):
        return vec
    return [x / norm for x in vec]


def _default_model_loader(model_id: str, cache_dir: Path, local_files_only: bool) -> Any:
    cache_dir.mkdir(parents=True, exist_ok=True)
    if local_files_only:
        os.environ["HF_HUB_OFFLINE"] = "1"
    from fastembed import TextEmbedding

    kwargs: dict[str, Any] = {
        "model_name": model_id,
        "cache_dir": str(cache_dir),
        "providers": ["CPUExecutionProvider"],
    }
    if local_files_only:
        kwargs["local_files_only"] = True
    try:
        return TextEmbedding(**kwargs)
    except TypeError:
        kwargs.pop("local_files_only", None)
        kwargs.pop("providers", None)
        return TextEmbedding(**kwargs)


def embed_texts(
    texts: list[str],
    model_id: str = DEFAULT_MODEL_ID,
    cache_dir: Path | None = None,
    *,
    local_files_only: bool = False,
    model_loader: Callable[[str, Path, bool], Any] | None = None,
) -> dict[str, Any]:
    target_cache = cache_dir if cache_dir is not None else default_cache_dir()
    if not texts:
        return {
            "vectors": [],
            "model_id": model_id,
            "model_version": MODEL_VERSION,
            "dims": DEFAULT_DIMS,
            "skipped": False,
        }
    loader = model_loader or _default_model_loader
    model = loader(model_id, target_cache, local_files_only)
    raw_vectors = list(model.embed(texts))
    vectors = [l2_normalize(v.tolist() if hasattr(v, "tolist") else v) for v in raw_vectors]
    dims = len(vectors[0]) if vectors else DEFAULT_DIMS
    return {
        "vectors": vectors,
        "model_id": model_id,
        "model_version": MODEL_VERSION,
        "dims": dims,
        "skipped": False,
    }


def match_pictures(req: AdapterRequest, texts: list[str], images: Any, models: Path) -> AdapterResult:
    if not texts or not isinstance(images, list) or not images or not all(isinstance(i, str) for i in images):
        return AdapterResult(ok=False, error_code="INVALID_MEDIA", error_reason="payload.images має бути списком шляхів")
    emit_step(req, "RUNNING", 10, f"CLIP · {len(texts)} сцен, {len(images)} кадрів")
    try:
        data: dict[str, Any] = {"scores": shot_match.scores(texts, images, models), "skipped": False}
    except Exception as exc:  # noqa: BLE001 — the script model's own choice stays
        data = {"scores": [], "skipped": True, "reason": str(exc)}
    emit_step(req, "DONE", 100, "CLIP пропущено" if data["skipped"] else "Кадри оцінено")
    return AdapterResult(ok=True, data=data)


def process_request(
    req: AdapterRequest,
    *,
    model_loader: Callable[[str, Path, bool], Any] | None = None,
) -> AdapterResult:
    p = req.payload
    texts = p.get("texts")
    if not isinstance(texts, list) or not all(isinstance(t, str) for t in texts):
        return AdapterResult(
            ok=False,
            error_code="INVALID_MEDIA",
            error_reason="payload.texts має бути списком рядків",
        )
    if "images" in p:
        return match_pictures(req, texts, p["images"], Path(str(p.get("models_dir") or default_cache_dir().parent / "clip")))
    model_id = str(p.get("model_id") or DEFAULT_MODEL_ID).strip() or DEFAULT_MODEL_ID
    raw_cache = p.get("cache_dir")
    cache_dir = Path(str(raw_cache)) if raw_cache else default_cache_dir()
    local_only = bool(p.get("local_files_only", False))

    emit_step(req, "RUNNING", 10, f"FastEmbed · {len(texts)} текстів")
    try:
        data = embed_texts(
            texts,
            model_id=model_id,
            cache_dir=cache_dir,
            local_files_only=local_only,
            model_loader=model_loader,
        )
    except Exception as exc:  # noqa: BLE001 — graceful fallback to lexical matching
        emit_step(req, "DONE", 100, "FastEmbed пропущено (fallback)")
        return AdapterResult(
            ok=True,
            data={
                "vectors": [],
                "model_id": model_id,
                "model_version": MODEL_VERSION,
                "dims": 0,
                "skipped": True,
                "reason": str(exc),
            },
        )
    emit_step(req, "DONE", 100, f"Готово · {len(data['vectors'])} векторів")
    return AdapterResult(ok=True, data=data)


def main() -> int:
    force_utf8_stdio()
    raw = sys.stdin.read().strip()
    if not raw:
        emit(AdapterResult(ok=False, error_code="INVALID_MEDIA", error_reason="порожній stdin"))
        return 1
    try:
        req = AdapterRequest.model_validate_json(raw)
    except ValidationError as exc:
        emit(AdapterResult(ok=False, error_code="INVALID_MEDIA", error_reason=str(exc)))
        return 1
    res = process_request(req)
    emit(res)
    return 0 if res.ok else 1


if __name__ == "__main__":
    raise SystemExit(main())
