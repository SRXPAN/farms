"""Optional offline CPU Kokoro-ONNX TTS engine for en-US (no CUDA).

Prioritized for English when local model files exist in tools/models/kokoro/
(kokoro-v1.0.onnx + voices-v1.0.bin). Piper handles local fallback.
"""

from __future__ import annotations

import re
import wave
from pathlib import Path
from typing import Any

from local_tts import PAUSE_MS, SENTENCE_SPLIT, distribute_words
from text_clean import spoken_tokens

DEFAULT_KOKORO_VOICE = "af_heart"
KOKORO_VOICE_RE = re.compile(r"^[ab][fm]_[a-z0-9_]{2,32}$")


def model_files(kokoro_dir: Path) -> tuple[Path, Path] | None:
    """Return (onnx_path, voices_path) when local Kokoro weights are present, else None."""
    onnx_path = kokoro_dir / "kokoro-v1.0.onnx"
    voices_path = kokoro_dir / "voices-v1.0.bin"
    try:
        if all(p.is_file() and p.stat().st_size > 0 for p in (onnx_path, voices_path)):
            return onnx_path, voices_path
    except OSError:
        return None
    return None


def pick_voice(override: str = "") -> str:
    v = (override or "").strip()
    if v and KOKORO_VOICE_RE.fullmatch(v):
        return v
    return DEFAULT_KOKORO_VOICE


def _float_to_int16_pcm(samples) -> bytes:
    """Convert float32 samples in [-1.0, 1.0] to little-endian 16-bit PCM bytes."""
    import numpy as np

    arr = np.asarray(samples, dtype=np.float32)
    if arr.ndim != 1 or not arr.size or not np.isfinite(arr).all():
        raise ValueError("Kokoro: invalid mono samples")
    clipped = np.clip(arr, -1.0, 1.0)
    pcm = (clipped * 32767.0).astype("<i2")
    if not pcm.any():
        raise ValueError("Kokoro: silent sentence")
    return pcm.tobytes()


def synthesize_kokoro(
    text: str,
    onnx_path: Path,
    voices_path: Path,
    out_part: Path,
    *,
    voice: str = DEFAULT_KOKORO_VOICE,
    rate_pct: int = 0,
    scenes: list[str] | None = None,
    on_sentence=None,
    engine_factory=None,
) -> tuple[list[dict[str, Any]], int]:
    """Synthesize English speech on CPU via kokoro-onnx; return (word timestamps, duration_ms)."""
    if engine_factory is None:
        import onnxruntime as ort
        from kokoro_onnx import Kokoro

        session = ort.InferenceSession(str(onnx_path), providers=["CPUExecutionProvider"])
        engine = Kokoro.from_session(session, str(voices_path))
    else:
        engine = engine_factory(str(onnx_path), str(voices_path))

    sentences = [s.strip() for scene in scenes or [text] for s in SENTENCE_SPLIT.split(scene) if spoken_tokens(s)]
    speed = min(1.5, max(0.65, 1.0 + rate_pct / 100.0))
    pcm = bytearray()
    words: list[dict[str, Any]] = []
    sample_rate = 0

    for i, sent in enumerate(sentences):
        samples, sr = engine.create(sent, voice=voice, speed=speed, lang="en-us")
        if not 8000 <= sr <= 96000 or (sample_rate and sr != sample_rate):
            raise ValueError("Kokoro: invalid or changing sample rate")
        sample_rate = int(sr)
        audio = _float_to_int16_pcm(samples)
        start_ms = len(pcm) / 2 / sample_rate * 1000
        phrase = distribute_words(sent, start_ms, len(audio) / 2 / sample_rate * 1000)
        phrase[0]["start_ms"] = round(start_ms)
        words.extend(phrase)
        pcm += audio + b"\x00\x00" * int(sample_rate * PAUSE_MS / 1000)
        if on_sentence:
            on_sentence(i + 1, len(sentences))

    if not pcm or not words:
        raise RuntimeError("Kokoro не згенерував аудіо")
    with wave.open(str(out_part), "wb") as wf:
        wf.setnchannels(1)
        wf.setsampwidth(2)
        wf.setframerate(sample_rate)
        wf.writeframes(bytes(pcm))
    return words, round(len(pcm) / 2 / sample_rate * 1000)
