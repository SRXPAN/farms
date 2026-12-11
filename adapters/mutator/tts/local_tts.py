"""100 % offline CPU fallback: Piper (onnxruntime, no CUDA) with sentence-accurate word timestamps.

Each sentence is synthesised separately, so its start/end on the narration timeline is exact; words
inside a sentence are spread proportionally to their letter count. Scene cuts in the core fall on
sentence boundaries, which therefore stay in sync with the voice.
"""

from __future__ import annotations

import re
import wave
from pathlib import Path
from typing import Any

from text_clean import spoken_tokens

LOCAL_VOICES = {
    "pl": "pl_PL-darkman-medium",
    "es": "es_ES-sharvard-medium",
    "en": "en_US-lessac-medium",
    "uk": "uk_UA-ukrainian_tts-medium",
}
SENTENCE_SPLIT = re.compile(r"(?<=[.!?…])\s+")
PAUSE_MS = 180


def model_path(models_dir: Path, language: str, override: str = "") -> Path:
    lang = (language or "en").lower().replace("_", "-").split("-")[0]
    name = override or LOCAL_VOICES.get(lang)
    if not name:
        raise FileNotFoundError(f"немає локального голосу Piper для мови {language!r} (є: {', '.join(LOCAL_VOICES)})")
    path = models_dir / f"{name}.onnx"
    if not path.is_file() or not path.with_suffix(".onnx.json").is_file():
        raise FileNotFoundError(f"модель Piper не знайдена: {path} (завантажте piper_tts.download_voices {name})")
    return path


def distribute_words(sentence: str, start_ms: float, dur_ms: float) -> list[dict[str, Any]]:
    """Spread spoken words over a sentence's audio, weighted by letters (short lead/tail silence)."""
    tokens = spoken_tokens(sentence)
    if not tokens or dur_ms <= 0:
        return []
    lead, tail = dur_ms * 0.06, dur_ms * 0.10
    weights = [sum(ch.isalnum() for ch in t) + 1 for t in tokens]
    unit = (dur_ms - lead - tail) / sum(weights)
    cursor = start_ms + lead
    out: list[dict[str, Any]] = []
    for tok, w in zip(tokens, weights, strict=True):
        span = unit * w
        word = re.sub(r"^\W+|\W+$", "", tok) or tok
        out.append({"start_ms": round(cursor), "end_ms": round(cursor + span * 0.92), "word": word})
        cursor += span
    return out


def _load_voice(path: Path):
    try:
        from piper_tts import PiperVoice
    except ImportError:  # piper-tts < 1.9 package name
        from piper import PiperVoice
    return PiperVoice.load(str(path), use_cuda=False)


def synthesize_local(
    text: str, path: Path, out_part: Path, on_sentence=None, scenes=None
) -> tuple[list[dict[str, Any]], int]:
    """Write a mono 16-bit WAV to out_part; return (word timestamps, duration_ms)."""
    voice = _load_voice(path)
    sentences = [s.strip() for scene in scenes or [text] for s in SENTENCE_SPLIT.split(scene) if spoken_tokens(s)]
    pcm = bytearray()
    words: list[dict[str, Any]] = []
    rate = 22050
    for i, sent in enumerate(sentences):
        audio = bytearray()
        for chunk in voice.synthesize(sent):
            rate = chunk.sample_rate
            audio += chunk.audio_int16_bytes
        if not audio or not any(audio):
            raise RuntimeError(f"Piper: empty sentence {i + 1}")
        start_ms = len(pcm) / 2 / rate * 1000
        phrase = distribute_words(sent, start_ms, len(audio) / 2 / rate * 1000)
        # Anchor scene cuts to the exact PCM offset rather than the estimated lead silence.
        phrase[0]["start_ms"] = round(start_ms)
        words += phrase
        pcm += audio + b"\x00\x00" * int(rate * PAUSE_MS / 1000)
        if on_sentence:
            on_sentence(i + 1, len(sentences))
    if not pcm or not words:
        raise RuntimeError("Piper не згенерував аудіо")
    with wave.open(str(out_part), "wb") as wf:
        wf.setnchannels(1)
        wf.setsampwidth(2)
        wf.setframerate(rate)
        wf.writeframes(bytes(pcm))
    return words, round(len(pcm) / 2 / rate * 1000)
