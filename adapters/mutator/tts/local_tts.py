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

import numpy as np

import piper_align
import sound
from speech_locale import lang_key
from text_clean import spoken_tokens

# A model with several people in it: «uk_UA-ukrainian_tts-medium#mykyta».
PIPER_VOICE_RE = re.compile(r"[a-z]{2}_[A-Z]{2}-[a-zA-Z0-9_-]+(?:#[a-zA-Z0-9_]+)?")
LOCAL_VOICES = {
    "en-gb": "en_GB-cori-medium",
    "fr": "fr_FR-siwis-medium",
    "de": "de_DE-thorsten-medium",
    "pl": "pl_PL-darkman-medium",
    "es": "es_ES-sharvard-medium",
    "en": "en_US-lessac-medium",
    "uk": "uk_UA-ukrainian_tts-medium",
}
SENTENCE_SPLIT = re.compile(r"(?<=[.!?…])\s+")
PAUSE_MS = 180
# A tempo change is repeated until the narration is this close to the requested length.
TEMPO_TOLERANCE = 0.01
TEMPO_PASSES = 4


def model_path(models_dir: Path, language: str, override: str = "") -> Path:
    lang = lang_key(language)
    name = override or LOCAL_VOICES.get(lang)
    if override.lower().startswith("en_gb-alan-"):
        raise ValueError("Alan не має комерційної ліцензії. Оберіть Cori або Kokoro")
    if override and (not PIPER_VOICE_RE.fullmatch(override) or lang_key(override) != lang):
        raise FileNotFoundError("невідповідна мова моделі Piper")
    if not name:
        raise FileNotFoundError(f"немає локального голосу Piper для мови {language!r} (є: {', '.join(LOCAL_VOICES)})")
    path = models_dir / f"{name.partition('#')[0]}.onnx"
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
    return piper_align.load_aligned_voice(path)


def rate_percent(rate: str) -> int:
    """edge-tts rate notation ("+5%", "-10%") as a number; Piper gets the same tempo change."""
    match = re.fullmatch(r"([+-]\d{1,2})%", rate.strip())
    if not match:
        raise ValueError(f"некоректний темп {rate!r}")
    return int(match[1])


def speaker_of(voice, name: str) -> int | None:
    """The number of a person inside the model; None keeps the first one."""
    person = name.partition("#")[2]
    if not person:
        return None
    known = getattr(voice.config, "speaker_id_map", None) or {}
    if person not in known:
        raise FileNotFoundError(f"у моделі Piper немає голосу {person!r}")
    return int(known[person])


def _tempo(voice, scale: float, speaker: int | None = None):
    """Synthesis settings for a stretched voice or another person; None keeps the defaults."""
    if scale == 1 and speaker is None:
        return None
    try:
        from piper_tts import SynthesisConfig
    except ImportError:
        from piper import SynthesisConfig
    return SynthesisConfig(length_scale=voice.config.length_scale * scale, speaker_id=speaker)


def synthesize_local(
    text: str, path: Path, out_part: Path, on_sentence=None, scenes=None, rate_pct: int = 0, voice=None, speaker: int | None = None
) -> tuple[list[dict[str, Any]], int]:
    """Write a mono 16-bit WAV to out_part; return (word timestamps, duration_ms)."""
    voice = voice or _load_voice(path)
    sentences = [s.strip() for scene in scenes or [text] for s in SENTENCE_SPLIT.split(scene) if spoken_tokens(s)]
    pcm, words, rate = _speak(voice, sentences, 1, on_sentence, speaker)
    if rate_pct:
        pcm, words, rate = _fit_tempo(voice, sentences, rate_pct, (pcm, words, rate), on_sentence, speaker)
    with wave.open(str(out_part), "wb") as wf:
        wf.setnchannels(1)
        wf.setsampwidth(2)
        wf.setframerate(rate)
        wf.writeframes(bytes(pcm))
    return words, round(len(pcm) / 2 / rate * 1000)


def _fit_tempo(voice, sentences: list[str], rate_pct: int, normal, on_sentence, speaker=None):
    """Piper rounds phoneme lengths, so length_scale alone gives about half of the requested change.
    Measure each take and correct the scale until the narration has the requested length."""

    def length(take) -> float:
        return len(take[0]) / take[2]

    target = length(normal) * 100 / (100 + rate_pct)
    best, previous, scale = normal, (1.0, length(normal)), 100 / (100 + rate_pct)
    for _ in range(TEMPO_PASSES):
        take = _speak(voice, sentences, scale, on_sentence, speaker)
        got = length(take)
        if abs(got - target) < abs(length(best) - target):
            best = take
        slope = (got - previous[1]) / (scale - previous[0])
        if abs(got / target - 1) <= TEMPO_TOLERANCE or slope <= 0:
            break
        previous = (scale, got)
        scale = min(1.8, max(0.5, scale + (target - got) / slope))
        if scale == previous[0]:
            break
    return best


def _speak(voice, sentences: list[str], scale: float, on_sentence, speaker=None) -> tuple[bytearray, list[dict[str, Any]], int]:
    """One take: 16-bit mono PCM, word timestamps and the sample rate."""
    tempo = _tempo(voice, scale, speaker)
    pcm = bytearray()
    words: list[dict[str, Any]] = []
    rate = 22050
    for i, sent in enumerate(sentences):
        audio = bytearray()
        chunks = piper_align.synthesize_sentence(voice, sent, tempo)
        for chunk in chunks:
            rate = chunk.sample_rate
            audio += chunk.audio_int16_bytes
        if not audio or not any(audio):
            raise RuntimeError(f"Piper: empty sentence {i + 1}")
        start_ms = len(pcm) / 2 / rate * 1000
        dur_ms = len(audio) / 2 / rate * 1000
        phrase = piper_align.align_chunks(sent, chunks, start_ms, dur_ms)
        if not phrase:
            heard = np.frombuffer(bytes(audio), dtype="<i2").astype(np.float32) / 32768
            phrase = sound.words_on(sent, start_ms, heard, rate) or distribute_words(sent, start_ms, dur_ms)
        # Anchor scene cuts to the exact PCM offset rather than the estimated lead silence.
        phrase[0]["start_ms"] = round(start_ms)
        words += phrase
        pcm += audio + b"\x00\x00" * int(rate * PAUSE_MS / 1000)
        if on_sentence:
            on_sentence(i + 1, len(sentences))
    if not pcm or not words:
        raise RuntimeError("Piper не згенерував аудіо")
    return pcm, words, rate
