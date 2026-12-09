from __future__ import annotations

import json
import os
import subprocess
import sys
import wave
from pathlib import Path
from types import SimpleNamespace

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import main as adapter


def _make_wav(path: Path, seconds: float = 1.0, rate: int = 16000) -> Path:
    with wave.open(str(path), "wb") as wf:
        wf.setnchannels(1)
        wf.setsampwidth(2)
        wf.setframerate(rate)
        wf.writeframes(b"\x00\x00" * int(rate * seconds))
    return path


def test_dry_run_batch_subprocess(tmp_path: Path) -> None:
    req = adapter.AdapterRequest(
        job_id="src_batch",
        stage="ingestion",
        schema_version="1.1",
        workdir=str(tmp_path),
        items=[
            adapter.AdapterRequestItem(item_id="item_1", payload={"audio_path": "a.wav"}),
            adapter.AdapterRequestItem(item_id="item_2", payload={"audio_path": "b.wav"}),
        ],
        dry_run=True,
    )
    proc = subprocess.run(
        [sys.executable, str(Path(__file__).resolve().parents[1] / "main.py")],
        input=req.model_dump_json() + "\n",
        capture_output=True,
        text=True,
        check=False,
    )
    assert proc.returncode == 0
    lines = [json.loads(line) for line in proc.stdout.strip().splitlines()]
    assert len(lines) == 3
    assert lines[0]["item_id"] == "item_1" and lines[0]["status"] == "DONE"
    assert lines[1]["item_id"] == "item_2" and lines[1]["status"] == "DONE"
    assert lines[2]["type"] == "result" and lines[2]["ok"] is True
    assert len(lines[2]["items"]) == 2


def test_mocked_batch_loads_model_once_and_isolates_failure(monkeypatch, tmp_path: Path) -> None:
    wav1 = _make_wav(tmp_path / "one.wav")
    wav3 = _make_wav(tmp_path / "three.wav")
    out1 = tmp_path / "out1" / "transcript.json"
    out3 = tmp_path / "out3" / "transcript.json"

    init_count = 0

    class FakeModel:
        def __init__(self, model_name: str, device: str, compute_type: str) -> None:
            nonlocal init_count
            init_count += 1
            self.model_name = model_name
            self.device = device
            self.compute_type = compute_type

        def transcribe(self, audio_path: str, **kwargs):
            seg = SimpleNamespace(
                start=0.0,
                end=1.5,
                text="Привіт світе",
                no_speech_prob=0.02,
                words=[SimpleNamespace(start=0.0, end=0.7, word="Привіт", probability=0.95)],
            )
            info = SimpleNamespace(language="uk", language_probability=0.99, duration=1.5)
            return iter([seg]), info

    monkeypatch.setattr(adapter, "WhisperModel", FakeModel)

    req = adapter.AdapterRequest(
        job_id="src_batch",
        stage="ingestion",
        schema_version="1.1",
        workdir=str(tmp_path),
        payload={"model": "small", "device": "cpu"},
        items=[
            adapter.AdapterRequestItem(item_id="item_1", payload={"audio_path": str(wav1), "output_path": str(out1)}),
            adapter.AdapterRequestItem(item_id="item_2", payload={"audio_path": str(tmp_path / "missing.wav")}),
            adapter.AdapterRequestItem(item_id="item_3", payload={"audio_path": str(wav3), "output_path": str(out3)}),
        ],
    )
    res = adapter.process_request(req)
    assert init_count == 1
    assert res.ok is True and res.items is not None
    assert res.items[0].ok is True and out1.exists() and not Path(f"{out1}.part").exists()
    assert res.items[1].ok is False and res.items[1].error_code == "INVALID_MEDIA"
    assert res.items[2].ok is True and out3.exists()


def test_real_offline_ctranslate2_tiny_wav(monkeypatch, tmp_path: Path) -> None:
    models_dir = Path(__file__).resolve().parents[4] / "tools" / "models"
    if not models_dir.is_dir():
        return
    monkeypatch.setenv("HF_HOME", str(models_dir))
    monkeypatch.setenv("HF_HUB_OFFLINE", "1")

    wav_path = _make_wav(tmp_path / "silence.wav", seconds=1.0)
    out_path = tmp_path / "tiny_transcript.json"
    req = adapter.AdapterRequest(
        job_id="src_offline_smoke",
        stage="ingestion",
        schema_version="1.1",
        workdir=str(tmp_path),
        payload={"model": "tiny", "device": "cpu", "compute_type": "int8", "vad_filter": False},
        items=[
            adapter.AdapterRequestItem(item_id="tiny_1", payload={"audio_path": str(wav_path), "output_path": str(out_path)}),
        ],
    )
    res = adapter.process_request(req)
    assert res.ok is True and res.items is not None and res.items[0].ok is True
    assert out_path.exists()
    data = json.loads(out_path.read_text(encoding="utf-8"))
    assert data["device"] == "cpu"
    assert os.path.exists(out_path)
