"""Contract and unit tests for the CPU-only FastEmbed semantic_embed adapter."""

from __future__ import annotations

import hashlib
import json
import math
import subprocess
import sys
from pathlib import Path

import pytest

import main as embed_main

ADAPTER_DIR = Path(__file__).resolve().parent


class _FakeModel:
    """Deterministic 384-dim unit-norm mock embedder for offline unit tests."""

    def embed(self, texts: list[str]) -> list[list[float]]:
        out: list[list[float]] = []
        for text in texts:
            digest = hashlib.sha256(text.encode("utf-8")).digest()
            raw = [((digest[i % len(digest)] + i * 7) % 255) - 127.0 for i in range(embed_main.DEFAULT_DIMS)]
            out.append(raw)
        return out


def _req(payload: dict) -> embed_main.AdapterRequest:
    return embed_main.AdapterRequest(
        job_id="sem_test_1",
        stage="ingestion",
        schema_version="1.0",
        workdir=str(ADAPTER_DIR),
        payload=payload,
    )


def test_fastembed_import_no_torch() -> None:
    import fastembed

    assert hasattr(fastembed, "TextEmbedding")
    assert "torch" not in sys.modules


def test_empty_texts_returns_empty_vectors() -> None:
    res = embed_main.process_request(_req({"texts": []}), model_loader=lambda *_: _FakeModel())
    assert res.ok is True
    assert res.data is not None
    assert res.data["vectors"] == []
    assert res.data["dims"] == 384
    assert res.data["model_id"] == embed_main.DEFAULT_MODEL_ID
    assert res.data["model_version"] == "1"


def test_utf8_dimensionality_and_normalization() -> None:
    samples = [
        "Перефразована стара новина про нову карту у грі",
        "Та сама гра, але нова подія сезону",
        "Why the secret economy works in Vice City",
    ]
    res = embed_main.process_request(
        _req({"texts": samples, "model_id": embed_main.DEFAULT_MODEL_ID}),
        model_loader=lambda *_: _FakeModel(),
    )
    assert res.ok is True
    assert res.data is not None
    vecs = res.data["vectors"]
    assert len(vecs) == len(samples)
    assert res.data["dims"] == 384
    for v in vecs:
        assert len(v) == 384
        norm = math.sqrt(sum(x * x for x in v))
        assert abs(norm - 1.0) < 1e-5


def test_invalid_payload_rejected() -> None:
    res = embed_main.process_request(_req({"texts": "not-a-list"}))
    assert res.ok is False
    assert res.error_code == "INVALID_MEDIA"


def test_missing_model_graceful_skip() -> None:
    def _missing(*_: object) -> None:
        raise FileNotFoundError("weights missing")

    res = embed_main.process_request(_req({"texts": ["привіт"]}), model_loader=_missing)
    assert res.ok is True
    assert res.data is not None
    assert res.data["skipped"] is True
    assert res.data["vectors"] == []


def test_stdin_jsonl_contract_empty_and_utf8() -> None:
    payload = json.dumps(
        {
            "job_id": "cli_1",
            "stage": "ingestion",
            "schema_version": "1.0",
            "workdir": str(ADAPTER_DIR),
            "payload": {"texts": []},
        },
        ensure_ascii=False,
    )
    proc = subprocess.run(
        [sys.executable, str(ADAPTER_DIR / "main.py")],
        input=payload,
        text=True,
        encoding="utf-8",
        capture_output=True,
        check=False,
    )
    assert proc.returncode == 0, proc.stderr
    lines = [json.loads(line) for line in proc.stdout.strip().splitlines() if line.strip()]
    assert len(lines) >= 2
    assert lines[0]["type"] == "event"
    assert lines[-1]["type"] == "result"
    assert lines[-1]["ok"] is True
    assert lines[-1]["data"]["dims"] == 384


def test_real_model_if_cached() -> None:
    cache = embed_main.default_cache_dir()
    if not cache.exists() or not any(cache.rglob("*.onnx")):
        pytest.skip("optional fastembed weights not downloaded in tools/models/fastembed")
    res = embed_main.process_request(
        _req(
            {
                "texts": ["Нова карта у грі", "A new map in the game"],
                "cache_dir": str(cache),
                "local_files_only": True,
            }
        )
    )
    assert res.ok is True
    assert res.data is not None
    assert res.data["skipped"] is False
    assert res.data["dims"] == 384
    assert len(res.data["vectors"]) == 2
