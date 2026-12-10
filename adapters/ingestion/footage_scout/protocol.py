"""JSON/JSONL contract with the Go core (contracts/*.schema.json v1.1) for the footage_scout adapter."""

from __future__ import annotations

import os
import sys
from datetime import UTC, datetime
from pathlib import Path
from typing import Any, Literal

from pydantic import BaseModel, ConfigDict, Field

AdapterErrorCode = Literal["INVALID_MEDIA", "NEEDS_HUMAN", "PROXY_DOWN", "EXTRACTOR_OUTDATED", "TRANSIENT_ERROR"]
Status = Literal["IDLE", "RUNNING", "DONE", "NEEDS_HUMAN", "FAILED"]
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


def emit(model: BaseModel) -> None:
    print(model.model_dump_json(exclude_none=True), flush=True)


def emit_step(req: AdapterRequest, status: Status, pct: float, label: str, artifact: str | None = None) -> None:
    emit(
        PipelineEvent(
            job_id=req.job_id,
            brand_id=req.brand_id,
            status=status,
            progress_pct=max(0.0, min(100.0, pct)),
            step_label=label,
            artifact_path=artifact,
        )
    )


def force_utf8_stdio() -> None:
    """Windows pipes default to the ANSI code page; the Go core speaks UTF-8 JSON."""
    for stream in (sys.stdin, sys.stdout, sys.stderr):
        if hasattr(stream, "reconfigure"):
            stream.reconfigure(encoding="utf-8")


def direct_env() -> dict[str, str]:
    """Footage search/download always uses the host IP, never a paid proxy."""
    env = dict(os.environ)
    for k in PROXY_ENV_KEYS:
        env.pop(k, None)
    return env


def atomic_finalize(part: Path, final: Path) -> Path:
    if not part.exists() or part.stat().st_size == 0:
        raise FileNotFoundError(f"порожній або відсутній файл: {part}")
    with part.open("r+b") as fh:
        fh.flush()
        os.fsync(fh.fileno())
    os.replace(part, final)
    return final
