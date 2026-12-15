"""Offline unit tests for optional CPU Kokoro-ONNX English TTS integration."""

from __future__ import annotations

import sys
import wave
from pathlib import Path

import numpy as np

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))

import kokoro_tts
import main
from protocol import AdapterRequest


class _FakeKokoro:
    def __init__(self, _onnx: str, _voices: str) -> None:
        pass

    def create(self, text: str, *, voice: str, speed: float, lang: str):
        assert lang == "en-us"
        assert voice == "af_heart"
        assert 0.5 <= speed <= 1.6
        # Generate 0.6s of sine tone at 24 kHz
        t = np.linspace(0, 0.6, int(24000 * 0.6), endpoint=False, dtype=np.float32)
        return 0.3 * np.sin(2 * np.pi * 440.0 * t), 24000


def test_kokoro_missing_models_returns_none(tmp_path: Path):
    assert kokoro_tts.model_files(tmp_path) is None


def test_kokoro_synthesis_writes_wav_and_word_timestamps(tmp_path: Path):
    onnx = tmp_path / "kokoro-v1.0.onnx"
    voices = tmp_path / "voices-v1.0.bin"
    onnx.write_bytes(b"stub")
    voices.write_bytes(b"stub")
    assert kokoro_tts.model_files(tmp_path) == (onnx, voices)

    out_wav = tmp_path / "out.part.wav"
    words, dur_ms = kokoro_tts.synthesize_kokoro(
        "Hello world. Kokoro runs on CPU.",
        onnx,
        voices,
        out_wav,
        engine_factory=_FakeKokoro,
    )
    assert out_wav.is_file()
    assert len(words) == 6
    assert dur_ms > 1000
    with wave.open(str(out_wav), "rb") as wf:
        assert wf.getnchannels() == 1
        assert wf.getsampwidth() == 2
        assert wf.getframerate() == 24000


def test_run_local_prioritizes_kokoro_for_english_when_present(tmp_path: Path, monkeypatch):
    kdir = tmp_path / "kokoro"
    kdir.mkdir()
    (kdir / "kokoro-v1.0.onnx").write_bytes(b"stub")
    (kdir / "voices-v1.0.bin").write_bytes(b"stub")
    orig_synth = kokoro_tts.synthesize_kokoro
    monkeypatch.setattr(
        kokoro_tts,
        "synthesize_kokoro",
        lambda text, onnx, voices, out_part, **kw: orig_synth(text, onnx, voices, out_part, engine_factory=_FakeKokoro),
    )

    req = AdapterRequest(
        job_id="tts_kokoro_1",
        stage="mutator",
        schema_version="1.1",
        workdir=str(tmp_path / "work"),
        payload={
            "text": "Local English voice works fast.",
            "language": "en-US",
            "provider": "local",
            "kokoro_models_dir": str(kdir),
        },
    )
    Path(req.workdir).mkdir()
    res = main.process_request(req)
    assert res.ok
    assert res.data["engine"] == "kokoro"
    assert res.data["voice"] == "af_heart"
