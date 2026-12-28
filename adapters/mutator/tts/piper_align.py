"""Phoneme-level word alignment for local Piper TTS (CPU, no torch/CUDA).

Uses Piper 1.9.0 in-memory alignment graph patching (`onnx` exposes the VITS `w_ceil` / `Ceil`
duration tensor) and `synthesize(..., include_alignments=True)` to map exact sample durations onto
spoken word tokens. Any unsupported graph, exception, or token mismatch falls back cleanly to None
so `local_tts.distribute_words` takes over.
"""

from __future__ import annotations

import numbers
import re
from collections.abc import Sequence
from pathlib import Path
from typing import Any

import espeak_path
from text_clean import spoken_tokens
from uk_text import speakable
from vad_trim import shift_words_by_cuts

_BOUNDARY_PHONEMES = frozenset({"^", "$"})
_PUNCT_ONLY_RE = re.compile(r"""^[\s.,!?;:"'()\[\]{}<>«»„“”’`~…–—\-/\\]+$""")
_EDGE_PUNCT_RE = re.compile(r"^\W+|\W+$")


def expose_duration_output(model_path: Path) -> bytes | None:
    """Return serialized ONNX bytes with the duration (`w_ceil` / `Ceil`) tensor exposed, or None."""
    try:
        import onnx
    except ImportError:
        return None
    try:
        model = onnx.load(str(model_path))
        if not model.graph.node:
            return None
        try:
            from piper_tts.patch_voice_with_alignment import add_alignment_output

            add_alignment_output(model)
            return model.SerializeToString()
        except ValueError:
            # Already exposed, or non-standard tensor naming (try explicit names before giving up).
            existing = {out.name for out in model.graph.output}
            candidates = [
                out
                for node in model.graph.node
                for out in node.output
                if "w_ceil" in out.lower() or "duration" in out.lower()
            ]
            if any(name in existing for name in candidates):
                return model.SerializeToString()
            if len(candidates) == 1:
                info = onnx.helper.ValueInfoProto()
                info.name = candidates[0]
                model.graph.output.append(info)
                return model.SerializeToString()
            return None
    except Exception:  # noqa: BLE001 — malformed/unsupported ONNX graph falls back cleanly
        return None


def load_aligned_voice(model_path: Path) -> Any:
    """Load a PiperVoice on CPU with in-memory alignment output enabled when supported."""
    try:
        from piper_tts import PiperVoice
    except ImportError:  # piper-tts < 1.9 package name
        from piper import PiperVoice
    data = espeak_path.piper_data()
    place = {"espeak_data_dir": data} if data else {}
    try:
        return PiperVoice.load(str(model_path), use_cuda=False, include_alignments=True, **place)
    except TypeError:
        return PiperVoice.load(str(model_path), use_cuda=False)
    except Exception:  # noqa: BLE001 — graph patch error must not break voice loading
        return PiperVoice.load(str(model_path), use_cuda=False, **place)


def synthesize_sentence(voice: Any, text: str, syn_config: Any = None) -> list[Any]:
    """Synthesize a sentence requesting phoneme alignments when the voice API supports them."""
    ptype = getattr(getattr(voice, "config", None), "phoneme_type", None)
    if str(getattr(ptype, "value", ptype)) == "text":
        text = speakable(text)
    try:
        return list(voice.synthesize(text, syn_config, include_alignments=True))
    except TypeError:
        return list(voice.synthesize(text, syn_config))


def _entry_fields(entry: Any) -> tuple[str, int] | None:
    if isinstance(entry, dict):
        phoneme = entry.get("phoneme")
        num_samples = entry.get("num_samples")
    else:
        phoneme = getattr(entry, "phoneme", None)
        num_samples = getattr(entry, "num_samples", None)
    if not isinstance(phoneme, str) or isinstance(num_samples, bool) or not isinstance(num_samples, numbers.Integral):
        return None
    val = int(num_samples)
    if val < 0:
        return None
    return phoneme, val


def _group_word_spans(alignments: Sequence[Any]) -> list[tuple[int, int]] | None:
    """Collect (start_sample, end_sample) spans for non-punctuation phoneme words."""
    cursor = 0
    groups: list[tuple[int, int]] = []
    cur_start: int | None = None
    cur_end = 0
    cur_text: list[str] = []

    def _flush() -> None:
        nonlocal cur_start, cur_end, cur_text
        if cur_start is not None:
            joined = "".join(cur_text)
            if joined and not _PUNCT_ONLY_RE.match(joined):
                groups.append((cur_start, cur_end))
            cur_start = None
            cur_end = 0
            cur_text = []

    for entry in alignments:
        parsed = _entry_fields(entry)
        if parsed is None:
            return None
        phoneme, num_samples = parsed
        span_start = cursor
        span_end = cursor + num_samples
        cursor = span_end

        if phoneme in _BOUNDARY_PHONEMES or not phoneme or phoneme.isspace():
            _flush()
            continue
        if cur_start is None:
            cur_start = span_start
        cur_end = span_end
        cur_text.append(phoneme)

    _flush()
    return groups


def map_phoneme_alignments(
    sentence: str,
    alignments: Sequence[Any],
    sample_rate: int,
    start_ms: float = 0.0,
    audio_duration_ms: float | None = None,
) -> list[dict[str, Any]] | None:
    """Map Piper phoneme alignments onto spoken word tokens; return None on any mismatch."""
    try:
        tokens = spoken_tokens(sentence)
        if not tokens or not alignments or sample_rate <= 0:
            return None
        groups = _group_word_spans(alignments)
        if not groups or len(groups) != len(tokens):
            return None

        floor_ms = max(0, round(start_ms))
        ceiling_ms = round(start_ms + audio_duration_ms) if audio_duration_ms is not None else None
        if ceiling_ms is not None and ceiling_ms <= floor_ms:
            return None

        out: list[dict[str, Any]] = []
        prev_end = floor_ms
        for tok, (s0, s1) in zip(tokens, groups, strict=True):
            ws = max(prev_end, round(start_ms + s0 * 1000.0 / sample_rate))
            we = max(ws + 1, round(start_ms + s1 * 1000.0 / sample_rate))
            if ceiling_ms is not None:
                if ws >= ceiling_ms:
                    return None
                we = min(ceiling_ms, we)
                if we <= ws:
                    return None
            word = _EDGE_PUNCT_RE.sub("", tok) or tok
            out.append({"start_ms": ws, "end_ms": we, "word": word})
            prev_end = we
        return out
    except Exception:  # noqa: BLE001 — fall back to distribute_words on any unexpected input
        return None


def align_chunks(
    sentence: str,
    chunks: Sequence[Any],
    start_ms: float,
    audio_duration_ms: float,
) -> list[dict[str, Any]] | None:
    """Align one sentence across 1+ Piper AudioChunks; return None if unavailable or mismatched."""
    if not chunks:
        return None
    sample_rate = getattr(chunks[0], "sample_rate", 0)
    if not isinstance(sample_rate, int) or sample_rate <= 0:
        return None
    merged: list[Any] = []
    for idx, chunk in enumerate(chunks):
        chunk_sr = getattr(chunk, "sample_rate", 0)
        al = getattr(chunk, "phoneme_alignments", None)
        if chunk_sr != sample_rate or not al:
            return None
        if idx > 0:
            merged.append({"phoneme": " ", "num_samples": 0})
        merged.extend(al)
    return map_phoneme_alignments(sentence, merged, sample_rate, start_ms=start_ms, audio_duration_ms=audio_duration_ms)


def recalculate_after_vad(
    words: list[dict[str, Any]],
    vad_cuts: Sequence[Sequence[int]],
    new_duration_ms: int | None = None,
) -> list[dict[str, Any]]:
    """Recalculate monotone non-negative word timestamps after Silero VAD pause removal."""
    if not words:
        return []
    cuts = [list(c) for c in vad_cuts] if vad_cuts else []
    return shift_words_by_cuts(words, cuts, new_duration_ms=new_duration_ms)
