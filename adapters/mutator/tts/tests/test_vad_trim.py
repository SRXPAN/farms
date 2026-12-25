"""Tests for Silero VAD ONNX CPU pause trimmer and RMS energy fallback."""

from __future__ import annotations

import importlib.util
import json
import sys
import wave
from pathlib import Path
from types import SimpleNamespace

import numpy as np
import pytest

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))

import local_tts
import main
import vad_trim
from protocol import AdapterRequest

REPO_ROOT = Path(__file__).resolve().parents[4]
SILERO_DIR = REPO_ROOT / "tools" / "models" / "silero"


def _write_pcm_wav(path: Path, segments: list[tuple[str, int, str]], sr: int = 24000) -> tuple[list[dict], int]:
    chunks: list[np.ndarray] = []
    words: list[dict] = []
    cursor_ms = 0
    for kind, dur_ms, label in segments:
        n = round(dur_ms * sr / 1000)
        if kind == "tone":
            t = np.linspace(0.0, dur_ms / 1000.0, n, endpoint=False, dtype=np.float32)
            sig = 0.35 * np.sin(2 * np.pi * 180.0 * t) + 0.2 * np.sin(2 * np.pi * 420.0 * t)
            chunks.append(sig.astype(np.float32))
            words.append({"start_ms": cursor_ms, "end_ms": cursor_ms + dur_ms, "word": label})
        else:
            chunks.append(np.zeros(n, dtype=np.float32))
        cursor_ms += dur_ms
    audio = np.concatenate(chunks)
    pcm = (np.clip(audio, -1.0, 1.0) * 32767.0).astype("<i2").tobytes()
    with wave.open(str(path), "wb") as wf:
        wf.setnchannels(1)
        wf.setsampwidth(2)
        wf.setframerate(sr)
        wf.writeframes(pcm)
    return words, cursor_ms


@pytest.mark.parametrize("use_silero", [True, False])
def test_vad_trim_shrinks_900ms_gap_and_shifts_words(tmp_path: Path, use_silero: bool) -> None:
    if use_silero and not (SILERO_DIR / "silero_vad.onnx").is_file():
        pytest.skip("silero_vad.onnx not present")
    wav_path = tmp_path / f"pause_{use_silero}.wav"
    words, dur_ms = _write_pcm_wav(
        wav_path,
        [("tone", 350, "Hello"), ("silence", 900, ""), ("tone", 350, "world")],
    )
    silero_arg = SILERO_DIR if use_silero else (tmp_path / "missing_silero")
    new_words, new_dur, trimmed_ms = vad_trim.trim_long_pauses(
        wav_path, words, dur_ms, silero_dir=silero_arg
    )
    assert trimmed_ms > 500
    assert new_dur == dur_ms - trimmed_ms
    gap_after = new_words[1]["start_ms"] - new_words[0]["end_ms"]
    assert 100 <= gap_after <= 190
    assert abs((words[1]["start_ms"] - new_words[1]["start_ms"]) - trimmed_ms) <= 2
    assert abs((new_words[1]["end_ms"] - new_words[1]["start_ms"]) - 350) <= 2
    main.validate_words(new_words, new_dur)
    with wave.open(str(wav_path), "rb") as wf:
        actual_ms = round(wf.getnframes() * 1000 / wf.getframerate())
    assert abs(actual_ms - new_dur) <= 2


def test_vad_trim_leaves_short_180ms_pauses_untouched(tmp_path: Path) -> None:
    wav_path = tmp_path / "short.wav"
    words, dur_ms = _write_pcm_wav(
        wav_path,
        [("tone", 400, "First"), ("silence", 180, ""), ("tone", 400, "second")],
    )
    before = wav_path.read_bytes()
    new_words, new_dur, trimmed_ms = vad_trim.trim_long_pauses(
        wav_path, words, dur_ms, silero_dir=SILERO_DIR
    )
    assert trimmed_ms == 0
    assert new_dur == dur_ms
    assert new_words == words
    assert wav_path.read_bytes() == before


@pytest.mark.parametrize("vad_enabled", [True, False])
def test_main_process_request_honors_vad_trim_flag(tmp_path: Path, monkeypatch, vad_enabled: bool) -> None:
    t = np.linspace(0.0, 0.35, round(16000 * 0.35), endpoint=False, dtype=np.float32)
    tone = (np.clip(0.4 * np.sin(2 * np.pi * 220.0 * t), -1.0, 1.0) * 32767.0).astype("<i2").tobytes()

    def load_fake(_path):
        def synth(_text, _tempo=None):
            return [SimpleNamespace(sample_rate=16000, audio_int16_bytes=tone)]

        return SimpleNamespace(synthesize=synth)

    monkeypatch.setattr(local_tts, "PAUSE_MS", 900)
    monkeypatch.setattr(local_tts, "model_path", lambda *a: Path("dummy.onnx"))
    monkeypatch.setattr(local_tts, "_load_voice", load_fake)

    workdir = tmp_path / f"work_{vad_enabled}"
    workdir.mkdir()
    req = AdapterRequest(
        job_id="vad_1",
        stage="mutator",
        schema_version="1.1",
        workdir=str(workdir),
        payload={
            "scenes": ["Alpha.", "Beta."],
            "provider": "local",
            "language": "uk-UA",
            "vad_trim": vad_enabled,
            "silero_models_dir": str(SILERO_DIR),
        },
    )
    res = main.process_request(req)
    assert res.ok, res.error_reason
    if vad_enabled:
        assert res.data["vad_trimmed_ms"] > 500
    else:
        assert res.data["vad_trimmed_ms"] == 0
    words = json.loads(Path(res.data["words_path"]).read_text(encoding="utf-8"))
    main.validate_words(words, res.data["duration_ms"])


def test_tts_venv_has_no_torch_or_nvidia() -> None:
    assert importlib.util.find_spec("torch") is None
    assert importlib.util.find_spec("silero_vad") is None
    import onnxruntime as ort

    assert "CPUExecutionProvider" in ort.get_available_providers()



def test_vad_trim_reports_cuts_on_output_timeline(tmp_path: Path) -> None:
    """Every splice is reported where it sits in the trimmed narration, and the threshold is honoured."""
    wav_path = tmp_path / "cuts.wav"
    words, dur_ms = _write_pcm_wav(
        wav_path,
        [("tone", 400, "One"), ("silence", 900, ""), ("tone", 400, "two"), ("silence", 260, ""), ("tone", 400, "three")],
    )
    cuts: list[list[int]] = []
    _, new_dur, trimmed_ms = vad_trim.trim_long_pauses(
        wav_path, words, dur_ms, silero_dir=tmp_path / "missing", max_pause_ms=250, cuts_out=cuts
    )
    assert len(cuts) == 2
    assert abs(sum(c[1] for c in cuts) - trimmed_ms) <= 2
    assert 400 <= cuts[0][0] <= 520 and cuts[1][0] < new_dur
    again = tmp_path / "again.wav"
    words, dur_ms = _write_pcm_wav(
        again,
        [("tone", 400, "One"), ("silence", 900, ""), ("tone", 400, "two"), ("silence", 260, ""), ("tone", 400, "three")],
    )
    kept: list[list[int]] = []
    vad_trim.trim_long_pauses(again, words, dur_ms, silero_dir=tmp_path / "missing", max_pause_ms=500, cuts_out=kept)
    assert len(kept) == 1


def test_pause_threshold_is_clamped() -> None:
    assert main._pause_ms({"vad_max_pause_ms": 50}) == 200
    assert main._pause_ms({"vad_max_pause_ms": 900}) == 500
    assert main._pause_ms({"vad_max_pause_ms": "x"}) == 300
    assert main._pause_ms({}) == 300


def test_kept_pause_follows_the_voice_studio() -> None:
    assert main._keep_ms({"vad_keep_pause_ms": 180}, 300) == 180
    assert main._keep_ms({"vad_keep_pause_ms": 20}, 300) == 80
    assert main._keep_ms({"vad_keep_pause_ms": 200}, 200) == 180  # always shorter than the pause it trims
    assert main._keep_ms({}, 300) == 120
