"""Offline unit tests for optional CPU Kokoro-ONNX English TTS integration."""

from __future__ import annotations

import json
import sys
import wave
from pathlib import Path
from types import SimpleNamespace

import numpy as np
import pytest

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))

import kokoro_tts
import local_tts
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


@pytest.mark.parametrize("provider", ["auto", "local"])
def test_run_local_prioritizes_kokoro_for_english_when_present(tmp_path: Path, monkeypatch, provider):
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

    def offline(*args):
        assert provider == "auto"
        raise RuntimeError("no edge voices")

    monkeypatch.setattr(main.edge, "synthesize_with_pool", offline)
    req = AdapterRequest(
        job_id="tts_kokoro_1",
        stage="mutator",
        schema_version="1.1",
        workdir=str(tmp_path / "work"),
        payload={
            "text": "Local English voice works fast.",
            "language": "en-US",
            "provider": provider,
            "kokoro_models_dir": str(kdir),
        },
    )
    Path(req.workdir).mkdir()
    res = main.process_request(req)
    assert res.ok
    assert res.data["engine"] == "kokoro"
    assert res.data["voice"] == "af_heart"
    assert res.data["fallbacks"] == (["no edge voices"] if provider == "auto" else [])


@pytest.mark.parametrize("samples", [[], [0.0, 0.0], [1e-10], [float("nan")], [float("inf")], [[1.0, 0.5]]])
def test_invalid_or_silent_samples_rejected(samples):
    with pytest.raises(ValueError):
        kokoro_tts._float_to_int16_pcm(samples)


def test_sample_rate_change_must_not_shift_scene_timing(tmp_path: Path):
    rates = iter([24000, 16000])
    engine = SimpleNamespace(create=lambda *a, **kw: (np.ones(24000), next(rates)))
    with pytest.raises(ValueError, match="sample rate"):
        kokoro_tts.synthesize_kokoro(
            "One. Two.", tmp_path, tmp_path, tmp_path / "out.part.wav", engine_factory=lambda *a: engine
        )
    assert not (tmp_path / "out.part.wav").exists()


@pytest.mark.parametrize("state", ["missing", "partial", "empty", "broken", "piper_override"])
def test_kokoro_fallback_keeps_piper_voice_and_scene_timing(tmp_path: Path, monkeypatch, capsys, state):
    if state != "missing":
        (tmp_path / "kokoro-v1.0.onnx").write_bytes(b"stub")
    if state not in {"missing", "partial"}:
        (tmp_path / "voices-v1.0.bin").write_bytes(b"" if state == "empty" else b"stub")
    piper = "en_US-lessac-medium"
    for suffix in (".onnx", ".onnx.json"):
        (tmp_path / (piper + suffix)).write_bytes(b"stub")
    attempted = []

    def broken_kokoro(text, onnx, voices, part, **kwargs):
        attempted.append(kwargs["voice"])
        part.write_bytes(b"unfinished")
        raise RuntimeError("private diagnostic")

    def load_piper(path):
        assert path.stem == piper
        assert not (tmp_path / "narration.part.wav").exists()
        chunk = SimpleNamespace(sample_rate=16000, audio_int16_bytes=b"\x10\x00" * 16000)
        return SimpleNamespace(synthesize=lambda *args: [chunk])

    monkeypatch.setattr(kokoro_tts, "synthesize_kokoro", broken_kokoro)
    monkeypatch.setattr(local_tts, "_load_voice", load_piper)
    override = state == "piper_override"
    req = AdapterRequest(
        job_id="tts_fallback",
        stage="mutator",
        schema_version="1.1",
        workdir=str(tmp_path),
        payload={
            "scenes": ["First scene.", "Second one."],
            "provider": "local",
            "language": "en-US",
            "local_voice": piper if override else "af_heart",
            "local_models_dir": str(tmp_path),
            "kokoro_models_dir": str(tmp_path),
            "vad_trim": False,
        },
    )
    result = main.process_request(req)
    assert result.ok, result.error_reason
    data = result.data
    assert (data["engine"], data["voice"]) == ("piper", piper)
    assert data.get("kokoro_fallback", False) is (not override)
    assert attempted == (["af_heart"] if state == "broken" else [])
    assert "private diagnostic" not in str(data) + capsys.readouterr().out
    assert not list(tmp_path.glob("*.part.*"))
    assert data["scene_word_counts"] == [2, 2]
    words = json.loads(Path(data["words_path"]).read_text(encoding="utf-8"))
    main.validate_words(words, data["duration_ms"])
    assert words[2]["start_ms"] == 1000 + local_tts.PAUSE_MS
