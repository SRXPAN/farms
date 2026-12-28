"""Optional CPU Kokoro-ONNX voices for US / British English and French."""

from __future__ import annotations

import re
import wave
from pathlib import Path
from typing import Any
from zipfile import ZipFile

import numpy as np

import espeak_path
import sound
from local_tts import PAUSE_MS, SENTENCE_SPLIT, distribute_words
from speech_locale import lang_key
from text_clean import spoken_tokens

DEFAULT_KOKORO_VOICE = "af_heart"
KOKORO_VOICE_RE = re.compile(r"(?:[ab][fm]_[a-z0-9_]{2,32}|ff_siwis)")
PHONEMES = {"en": "en-us", "en-gb": "en-gb", "fr": "fr-fr"}
VOICE_LANGUAGES = {"a": "en", "b": "en-gb", "f": "fr"}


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


def matches_language(voice: str, language: str) -> bool:
    return bool(KOKORO_VOICE_RE.fullmatch(voice)) and VOICE_LANGUAGES[voice[0]] == lang_key(language)


def pick_voice(override: str = "", language: str = "en", voices_path: Path | None = None) -> str:
    """Only enable an additional locale when its voice is in the installed NumPy archive."""
    key = lang_key(language)
    voice = override.strip()
    if voice and not matches_language(voice, key):
        raise ValueError("невідповідна мова голосу Kokoro")
    if key == "en":
        return voice or DEFAULT_KOKORO_VOICE
    if voices_path and key in PHONEMES:
        with ZipFile(voices_path) as archive:
            installed = sorted(
                item.filename[:-4]
                for item in archive.infolist()
                if item.file_size and item.filename.endswith(".npy") and matches_language(item.filename[:-4], key)
            )
        if installed and (not voice or voice in installed):
            return voice or installed[0]
    raise FileNotFoundError("потрібний голос Kokoro не встановлено")


def _float_to_int16_pcm(samples) -> bytes:
    """Convert float32 samples in [-1.0, 1.0] to little-endian 16-bit PCM bytes."""

    arr = np.asarray(samples, dtype=np.float32)
    if arr.ndim != 1 or not arr.size or not np.isfinite(arr).all():
        raise ValueError("Kokoro: invalid mono samples")
    clipped = np.clip(arr, -1.0, 1.0)
    pcm = (clipped * 32767.0).astype("<i2")
    if not pcm.any():
        raise ValueError("Kokoro: silent sentence")
    return pcm.tobytes()


def load_engine(onnx_path: Path, voices_path: Path):
    import onnxruntime as ort
    from kokoro_onnx import Kokoro

    session = ort.InferenceSession(str(onnx_path), providers=["CPUExecutionProvider"])
    espeak_path.guard_phonemizer()
    return Kokoro.from_session(session, str(voices_path))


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
    engine=None,
) -> tuple[list[dict[str, Any]], int]:
    """Synthesize speech on CPU using phonemes for the selected voice's locale."""
    if not KOKORO_VOICE_RE.fullmatch(voice):
        raise ValueError("непідтримуваний голос Kokoro")
    language = VOICE_LANGUAGES[voice[0]]
    if engine_factory is not None:
        engine = engine_factory(str(onnx_path), str(voices_path))
    elif engine is None:  # line by line narration passes a loaded one
        engine = load_engine(onnx_path, voices_path)

    sentences = [s.strip() for scene in scenes or [text] for s in SENTENCE_SPLIT.split(scene) if spoken_tokens(s)]
    speed = min(1.5, max(0.65, 1.0 + rate_pct / 100.0))
    pcm = bytearray()
    words: list[dict[str, Any]] = []
    sample_rate = 0

    for i, sent in enumerate(sentences):
        samples, sr = engine.create(sent, voice=voice, speed=speed, lang=PHONEMES[language])
        if not 8000 <= sr <= 96000 or (sample_rate and sr != sample_rate):
            raise ValueError("Kokoro: invalid or changing sample rate")
        sample_rate = int(sr)
        audio = _float_to_int16_pcm(samples)
        start_ms = len(pcm) / 2 / sample_rate * 1000
        phrase = sound.words_on(sent, start_ms, np.asarray(samples, dtype=np.float32), sample_rate) or distribute_words(
            sent, start_ms, len(audio) / 2 / sample_rate * 1000)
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
