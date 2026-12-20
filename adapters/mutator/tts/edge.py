"""edge-tts with a per-language voice pool: a voice the service drops (close code 1006,
ConnectionClosedBeforeAudio / NoAudioReceived) is skipped and the next voice is tried."""

from __future__ import annotations

import asyncio
import re
from pathlib import Path
from typing import Any

from speech_locale import lang_key

EDGE_VOICE_RE = re.compile(r"[a-z]{2}-[A-Z]{2}-[A-Za-z0-9]+Neural")
VOICE_POOLS = {
    "en-gb": ["en-GB-RyanNeural", "en-GB-SoniaNeural"],
    "fr": ["fr-FR-HenriNeural", "fr-FR-DeniseNeural"],
    "en": ["en-US-AndrewNeural", "en-US-ChristopherNeural", "en-US-GuyNeural", "en-US-BrianNeural", "en-US-AriaNeural"],
    "uk": ["uk-UA-OstapNeural", "uk-UA-PolinaNeural"],
    "pl": ["pl-PL-MarekNeural", "pl-PL-ZofiaNeural"],
    "es": ["es-ES-AlvaroNeural", "es-ES-ElviraNeural"],
    "de": ["de-DE-ConradNeural", "de-DE-KatjaNeural"],
    "pt": ["pt-BR-AntonioNeural", "pt-BR-FranciscaNeural"],
}
TICKS_PER_MS = 10_000  # edge-tts offsets/durations are in 100 ns ticks


def voice_candidates(voice: str, language: str) -> list[str]:
    """Do not silently narrate an unsupported language with an English voice."""
    key = lang_key(language)
    pool = VOICE_POOLS.get(key)
    if not pool or (voice and (not EDGE_VOICE_RE.fullmatch(voice) or lang_key(voice) != key)):
        raise ValueError("мова бренду або голос не підтримується Edge TTS")
    ordered = ([voice] if voice else []) + pool
    return list(dict.fromkeys(ordered))


async def synthesize(text: str, voice: str, rate: str, out_part: Path) -> list[dict[str, Any]]:
    """Stream audio into out_part and collect WordBoundary events as {start_ms, end_ms, word}."""
    import edge_tts

    communicate = edge_tts.Communicate(text, voice, rate=rate, boundary="WordBoundary")
    words: list[dict[str, Any]] = []
    with out_part.open("wb") as fh:
        async for chunk in communicate.stream():
            if chunk["type"] == "audio":
                fh.write(chunk["data"])
            elif chunk["type"] == "WordBoundary":
                start = int(chunk["offset"]) // TICKS_PER_MS
                end = start + int(chunk["duration"]) // TICKS_PER_MS
                words.append({"start_ms": start, "end_ms": max(end, start + 1), "word": str(chunk["text"])})
    if not words or out_part.stat().st_size == 0:
        raise RuntimeError("edge-tts не повернув аудіо або таймкоди слів")
    return words


def synthesize_with_pool(
    text: str, voices: list[str], rate: str, out_part: Path, on_skip, validate=None
) -> tuple[list[dict[str, Any]], str, list[str]]:
    """Try each voice until one returns audio. Returns (words, voice, failures); raises if all fail."""
    failures: list[str] = []
    for voice in voices:
        try:
            words = asyncio.run(asyncio.wait_for(synthesize(text, voice, rate, out_part), timeout=25))
            if validate:
                validate(out_part, words)
            return words, voice, failures
        except Exception as exc:  # noqa: BLE001 — every service/network error means "try the next voice"
            out_part.unlink(missing_ok=True)
            failures.append(f"{voice}: {type(exc).__name__}: {exc}"[:200])
            on_skip(voice, exc)
    raise RuntimeError("усі голоси edge-tts недоступні: " + " | ".join(failures))
