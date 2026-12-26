"""Optional AMD whisper.cpp Vulkan transcription runner (OSS #6).

Runs strictly inside Go's GPU_LOCK. Fails fast on missing binary, missing weights, SHA-256
mismatch, or Vulkan error so the Go core releases GPU_LOCK and falls back to faster-whisper CPU.
"""

from __future__ import annotations

import hashlib
import json
import subprocess
from pathlib import Path
from typing import Any


def verify_sha256(path: Path, expected_sha256: str) -> None:
    expected = expected_sha256.strip().lower()
    if len(expected) != 64:
        raise ValueError(f"whisper.cpp model has no pinned SHA-256 (config/models_manifest.json): {path.name}")
    h = hashlib.sha256()
    with path.open("rb") as fh:
        for chunk in iter(lambda: fh.read(1 << 20), b""):
            h.update(chunk)
    actual = h.hexdigest().lower()
    if actual != expected:
        raise ValueError(f"whisper.cpp model SHA-256 mismatch: got {actual}, expected {expected}")


def manifest_sha256(project_root: Path, model_path: Path) -> str:
    manifest = project_root / "config" / "models_manifest.json"
    if not manifest.is_file():
        return ""
    try:
        data = json.loads(manifest.read_text(encoding="utf-8"))
        resolved = model_path.resolve()
        for entry in data.get("models", []):
            cand = (project_root / str(entry.get("path") or "")).resolve()
            if cand == resolved:
                return str(entry.get("sha256") or "")
    except Exception:  # noqa: BLE001 — optional manifest lookup
        return ""
    return ""


def resolve_binary(payload: dict[str, Any], project_root: Path) -> Path:
    raw = str(payload.get("whisper_cpp_path") or "").strip()
    cands: list[Path] = []
    if raw:
        p = Path(raw)
        cands.append(p if p.is_absolute() else project_root / p)
    for name in ("whisper-cli.exe", "main.exe", "whisper-cli"):
        cands.append(project_root / "tools" / "whisper-cpp" / name)
    for c in cands:
        if c.is_file():
            return c.resolve()
    raise FileNotFoundError("whisper.cpp Vulkan binary not found (expected tools/whisper-cpp/whisper-cli.exe)")


def resolve_model(payload: dict[str, Any], project_root: Path) -> Path:
    raw = str(payload.get("whisper_cpp_model") or "").strip()
    p = Path(raw) if raw else project_root / "tools" / "models" / "whisper" / "ggml-small.bin"
    if not p.is_absolute():
        p = project_root / p
    if not p.is_file():
        raise FileNotFoundError(f"whisper.cpp GGML model not found: {p}")
    expected = str(payload.get("whisper_cpp_sha256") or "").strip() or manifest_sha256(project_root, p)
    verify_sha256(p, expected)
    return p.resolve()


def _ms(offset: Any) -> int:
    try:
        return max(0, int(offset))
    except (TypeError, ValueError):
        return 0


def parse_whisper_cpp_json(raw_json: dict[str, Any]) -> dict[str, Any]:
    """Convert whisper-cli -ojf output into the farm's transcript.json schema."""
    res = raw_json.get("result") or {}
    lang = str(res.get("language") or "en")
    segments: list[dict[str, Any]] = []
    max_end_ms = 0
    for item in raw_json.get("transcription") or []:
        offsets = item.get("offsets") or {}
        start_ms = _ms(offsets.get("from"))
        end_ms = max(start_ms, _ms(offsets.get("to")))
        max_end_ms = max(max_end_ms, end_ms)
        text = str(item.get("text") or "").strip()
        if not text:
            continue
        words: list[dict[str, Any]] = []
        for tok in item.get("tokens") or []:
            tok_txt = str(tok.get("text") or "")
            if not tok_txt.strip() or tok_txt.startswith("[_"):
                continue
            t_off = tok.get("offsets") or {}
            w_start = _ms(t_off.get("from"))
            w_end = max(w_start, _ms(t_off.get("to")))
            if tok_txt.startswith(" ") or not words:
                words.append({"start_ms": w_start, "end_ms": w_end, "word": tok_txt.strip()})
            else:
                words[-1]["word"] += tok_txt
                words[-1]["end_ms"] = max(words[-1]["end_ms"], w_end)
        segments.append({
            "start_ms": start_ms,
            "end_ms": end_ms,
            "text": text,
            "no_speech_prob": 0.0,
            "words": words,
        })
    return {
        "language": lang,
        "language_probability": 1.0,
        "duration_sec": round(max_end_ms / 1000.0, 3),
        "device": "vulkan",
        "backend": "whisper_cpp_vulkan",
        "segments": segments,
    }


def _to_wav_16k(audio_path: Path, wav_path: Path) -> None:
    cmd = [
        "ffmpeg", "-y", "-hide_banner", "-loglevel", "error",
        "-i", str(audio_path), "-ac", "1", "-ar", "16000", "-c:a", "pcm_s16le", str(wav_path),
    ]
    proc = subprocess.run(cmd, capture_output=True, text=True, timeout=300, check=False)
    if proc.returncode != 0 or not wav_path.is_file():
        raise RuntimeError(f"ffmpeg 16kHz wav conversion failed: {(proc.stderr or '').strip()[:200]}")


def transcribe_file(
    binary: Path,
    model_path: Path,
    audio_path: Path,
    workdir: Path,
    item_id: str,
    language: str | None = None,
) -> dict[str, Any]:
    wav_path = workdir / f"{item_id}.16k.wav"
    out_prefix = workdir / f"{item_id}.wcpp"
    json_path = Path(f"{out_prefix}.json")
    try:
        _to_wav_16k(audio_path, wav_path)
        # Without -l whisper-cli assumes English instead of detecting the language.
        cmd = [str(binary), "-m", str(model_path), "-f", str(wav_path), "-ojf", "-of", str(out_prefix),
               "-l", str(language or "auto")]
        proc = subprocess.run(cmd, capture_output=True, text=True, timeout=3600, check=False)
        if proc.returncode != 0 or not json_path.is_file():
            raise RuntimeError(f"whisper.cpp failed (exit {proc.returncode}): {(proc.stderr or '').strip()[:200]}")
        raw = json.loads(json_path.read_text(encoding="utf-8"))
        return parse_whisper_cpp_json(raw)
    finally:
        wav_path.unlink(missing_ok=True)
        json_path.unlink(missing_ok=True)
