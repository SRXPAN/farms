"""Silero VAD ONNX CPU pause trimmer with RMS energy-envelope fallback."""

from __future__ import annotations

import math
import os
import subprocess
import wave
from functools import lru_cache
from pathlib import Path
from typing import Any

import numpy as np

SILERO_SR = 16000
SILERO_WINDOW = 512
SILERO_CONTEXT = 64
VAD_SPEECH_THRESHOLD = 0.35
RMS_SILENCE_THRESHOLD = 0.015
FADE_MS = 8
MP3_DECODE_SR = 24000


@lru_cache(maxsize=2)
def _load_silero_session(model_path: str):
    import onnxruntime as ort

    return ort.InferenceSession(model_path, providers=["CPUExecutionProvider"])


def _candidate_gaps(words: list[dict[str, Any]], duration_ms: int, max_pause_ms: int) -> list[tuple[int, int]]:
    gaps = [(0, int(words[0]["start_ms"]))]
    gaps.extend((int(words[i]["end_ms"]), int(words[i + 1]["start_ms"])) for i in range(len(words) - 1))
    gaps.append((int(words[-1]["end_ms"]), duration_ms))
    return [(gs, ge) for gs, ge in gaps if ge - gs > max_pause_ms]


def _decode_audio(audio_path: Path) -> tuple[np.ndarray, int]:
    target_sr = MP3_DECODE_SR
    if audio_path.suffix.lower() == ".wav":
        with wave.open(str(audio_path), "rb") as wf:
            ch, sw, sr, raw = wf.getnchannels(), wf.getsampwidth(), wf.getframerate(), wf.readframes(wf.getnframes())
        if ch == 1 and sw == 2 and sr > 0:
            pcm = np.frombuffer(raw, dtype="<i2").astype(np.float32) / 32768.0
            if pcm.size == 0:
                raise RuntimeError("VAD trim: empty WAV audio")
            return pcm, sr
        target_sr = sr if sr > 0 else MP3_DECODE_SR

    cmd = ["ffmpeg", "-y", "-hide_banner", "-loglevel", "error", "-i", str(audio_path), "-ac", "1", "-ar", str(target_sr), "-f", "s16le", "pipe:1"]
    proc = subprocess.run(cmd, capture_output=True, check=False, timeout=30)
    if proc.returncode != 0 or not proc.stdout:
        raise RuntimeError(f"VAD trim: ffmpeg decode failed: {proc.stderr.decode('utf-8', errors='replace').strip() or proc.returncode}")
    pcm = np.frombuffer(proc.stdout, dtype="<i2").astype(np.float32) / 32768.0
    if pcm.size == 0:
        raise RuntimeError("VAD trim: empty decoded audio")
    return pcm, target_sr


def _resample_16k(samples: np.ndarray, sr: int) -> np.ndarray:
    if sr == SILERO_SR:
        return samples
    n16 = max(1, round(len(samples) * SILERO_SR / sr))
    return np.interp(np.linspace(0.0, 1.0, n16, endpoint=False), np.linspace(0.0, 1.0, len(samples), endpoint=False), samples).astype(np.float32)


def _score_silent_frames(samples_16k: np.ndarray, silero_dir: Path | None) -> list[bool]:
    n_frames = max(1, math.ceil(len(samples_16k) / SILERO_WINDOW))
    padded = np.zeros(n_frames * SILERO_WINDOW, dtype=np.float32)
    padded[: len(samples_16k)] = samples_16k
    onnx_path = (silero_dir or Path(__file__).resolve().parents[3] / "tools" / "models" / "silero") / "silero_vad.onnx"
    if onnx_path.is_file() and onnx_path.stat().st_size > 0:
        session = _load_silero_session(str(onnx_path))
        names = {inp.name for inp in session.get_inputs()}
        if "state" in names or ("h" in names and "c" in names):
            is_v5 = "state" in names
            state = np.zeros((2, 1, 128), dtype=np.float32)
            h, c = np.zeros((2, 1, 64), dtype=np.float32), np.zeros((2, 1, 64), dtype=np.float32)
            sr_arr = np.array(SILERO_SR if is_v5 else [SILERO_SR], dtype=np.int64)
            ctx = np.zeros((1, SILERO_CONTEXT), dtype=np.float32)
            flags: list[bool] = []
            for i in range(n_frames):
                chunk = padded[i * SILERO_WINDOW : (i + 1) * SILERO_WINDOW][None, :]
                if is_v5:
                    out, state = session.run(None, {"input": np.concatenate([ctx, chunk], axis=1), "state": state, "sr": sr_arr})
                    ctx = chunk[:, -SILERO_CONTEXT:]
                else:
                    out, h, c = session.run(None, {"input": chunk, "h": h, "c": c, "sr": sr_arr})
                flags.append(float(out.reshape(-1)[0]) < VAD_SPEECH_THRESHOLD)
            return flags

    rms = np.sqrt(np.mean(padded.reshape(n_frames, SILERO_WINDOW) ** 2, axis=1))
    return [bool(val < RMS_SILENCE_THRESHOLD) for val in rms]


def _longest_silent_span(gs: int, ge: int, silent_flags: list[bool]) -> tuple[int, int] | None:
    frame_ms = SILERO_WINDOW * 1000.0 / SILERO_SR
    best: tuple[int, int] | None = None
    cur: list[int] | None = None
    for k in range(max(0, int(gs // frame_ms)), min(len(silent_flags), math.ceil(ge / frame_ms))):
        a, b = max(gs, round(k * frame_ms)), min(ge, round((k + 1) * frame_ms))
        if silent_flags[k] and b > a:
            cur = [a, b] if cur is None else [cur[0], b]
        elif cur is not None:
            if best is None or (cur[1] - cur[0]) > (best[1] - best[0]):
                best = (cur[0], cur[1])
            cur = None
    if cur is not None and (best is None or (cur[1] - cur[0]) > (best[1] - best[0])):
        best = (cur[0], cur[1])
    return best


def _apply_fade(seg: np.ndarray, fade_len: int, *, at_start: bool) -> None:
    f = min(fade_len, seg.size)
    if f <= 0:
        return
    curve = 0.5 * (1.0 - np.cos(np.linspace(0.0, np.pi, f, dtype=np.float32)))
    if at_start:
        seg[:f] *= curve
    else:
        seg[-f:] *= curve[::-1]


def _splice_audio(samples: np.ndarray, sr: int, cuts: list[tuple[int, int]]) -> np.ndarray:
    fade_len = max(1, round(FADE_MS * sr / 1000.0))
    pieces: list[np.ndarray] = []
    prev = 0
    for c0, c1 in cuts:
        seg = samples[prev:c0].copy()
        if seg.size:
            if pieces:
                _apply_fade(seg, fade_len, at_start=True)
            _apply_fade(seg, fade_len, at_start=False)
            pieces.append(seg)
        prev = c1
    tail = samples[prev:].copy()
    if tail.size:
        if pieces:
            _apply_fade(tail, fade_len, at_start=True)
        pieces.append(tail)
    return np.concatenate(pieces) if pieces else samples[:0]


def _write_atomic(audio_path: Path, samples: np.ndarray, sr: int) -> None:
    pcm = (np.clip(samples, -1.0, 1.0) * 32767.0).astype("<i2").tobytes()
    part = audio_path.with_name(f"{audio_path.stem}.vad.part{audio_path.suffix}")
    try:
        if audio_path.suffix.lower() == ".wav":
            with wave.open(str(part), "wb") as wf:
                wf.setnchannels(1)
                wf.setsampwidth(2)
                wf.setframerate(sr)
                wf.writeframes(pcm)
        else:
            cmd = ["ffmpeg", "-y", "-hide_banner", "-loglevel", "error", "-f", "s16le", "-ar", str(sr), "-ac", "1", "-i", "pipe:0", "-c:a", "libmp3lame", "-b:a", "192k", str(part)]
            proc = subprocess.run(cmd, input=pcm, capture_output=True, check=False, timeout=30)
            if proc.returncode != 0 or not part.is_file() or part.stat().st_size == 0:
                raise RuntimeError(f"VAD trim: ffmpeg encode failed: {proc.stderr.decode('utf-8', errors='replace').strip() or proc.returncode}")
        with part.open("r+b") as fh:
            fh.flush()
            os.fsync(fh.fileno())
        os.replace(part, audio_path)
    except Exception:
        part.unlink(missing_ok=True)
        raise


def shift_words_by_cuts(
    words: list[dict[str, Any]],
    cuts_out: list[list[int]] | list[tuple[int, int]],
    new_duration_ms: int | None = None,
) -> list[dict[str, Any]]:
    """Recalculate monotone non-negative word timestamps from [out_pos_ms, removed_ms] VAD cuts."""
    if not words:
        return []
    cum_removed = 0
    offsets: list[tuple[float, float]] = []
    for entry in cuts_out:
        if len(entry) < 2:
            continue
        pos_out, dur = float(entry[0]), float(entry[1])
        if dur <= 0:
            continue
        offsets.append((pos_out + cum_removed, dur))
        cum_removed += dur

    def _shift_point(t: float) -> float:
        return t - sum(max(0.0, min(t, at + dur) - at) for at, dur in offsets)

    out: list[dict[str, Any]] = []
    last_end = 0
    for w in words:
        item = dict(w)
        orig_s = max(0, int(w["start_ms"]))
        orig_e = max(orig_s + 1, int(w["end_ms"]))
        orig_len = orig_e - orig_s
        s = max(last_end, round(_shift_point(orig_s)))
        e = max(s + 1, round(_shift_point(orig_e)))
        if new_duration_ms is not None and new_duration_ms > 0 and e > new_duration_ms:
            e = new_duration_ms
            if s >= e:
                s = max(last_end, e - min(orig_len, max(1, e - last_end)))
                s = max(0, min(s, e - 1))
        item["start_ms"], item["end_ms"], last_end = s, e, e
        out.append(item)
    return out


def _shift_words(words: list[dict[str, Any]], cuts: list[tuple[int, int]], sr: int, new_duration_ms: int) -> list[dict[str, Any]]:
    cuts_out: list[list[int]] = []
    removed = 0
    for c0, c1 in sorted(cuts):
        cuts_out.append([round((c0 - removed) * 1000.0 / sr), round((c1 - c0) * 1000.0 / sr)])
        removed += c1 - c0
    return shift_words_by_cuts(words, cuts_out, new_duration_ms=new_duration_ms)


def trim_long_pauses(
    audio_path: Path,
    words: list[dict[str, Any]],
    duration_ms: int,
    *,
    silero_dir: Path | None = None,
    max_pause_ms: int = 300,
    keep_pause_ms: int = 120,
    cuts_out: list[list[int]] | None = None,
) -> tuple[list[dict[str, Any]], int, int]:
    """Excise excess silence inside gaps > max_pause_ms, leaving keep_pause_ms and shifting timestamps.

    cuts_out, when given, receives [position_ms, removed_ms] of every splice on the output timeline.
    """
    if not words or duration_ms <= 0 or max_pause_ms <= keep_pause_ms:
        return words, duration_ms, 0
    gaps = _candidate_gaps(words, duration_ms, max_pause_ms)
    if not gaps:
        return words, duration_ms, 0

    samples, sr = _decode_audio(audio_path)
    silent_flags = _score_silent_frames(_resample_16k(samples, sr), silero_dir)
    before_keep, after_keep = keep_pause_ms // 2, keep_pause_ms - keep_pause_ms // 2

    cuts: list[tuple[int, int]] = []
    for gs, ge in gaps:
        span = _longest_silent_span(gs, ge, silent_flags)
        if not span or (span[1] - span[0]) <= keep_pause_ms:
            continue
        cut_start_ms, cut_end_ms = span[0] + before_keep, span[1] - after_keep
        if cut_end_ms <= cut_start_ms:
            continue
        c0 = max(round(gs * sr / 1000.0), min(samples.size, round(cut_start_ms * sr / 1000.0)))
        c1 = min(round(ge * sr / 1000.0), min(samples.size, round(cut_end_ms * sr / 1000.0)))
        if c1 > c0:
            cuts.append((c0, c1))

    if not cuts:
        return words, duration_ms, 0

    trimmed = _splice_audio(samples, sr, cuts)
    _write_atomic(audio_path, trimmed, sr)
    if cuts_out is not None:
        removed = 0
        for c0, c1 in sorted(cuts):
            cuts_out.append([round((c0 - removed) * 1000.0 / sr), round((c1 - c0) * 1000.0 / sr)])
            removed += c1 - c0
    new_duration_ms = max(1, round(trimmed.size * 1000.0 / sr))
    trimmed_ms = round(sum(c1 - c0 for c0, c1 in cuts) * 1000.0 / sr)
    return _shift_words(words, cuts, sr, new_duration_ms), new_duration_ms, trimmed_ms
