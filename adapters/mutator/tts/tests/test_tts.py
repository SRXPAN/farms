from __future__ import annotations

import json
import subprocess
import sys
import types
from pathlib import Path
from typing import ClassVar

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import main as adapter


def _req(tmp_path: Path, **payload) -> adapter.AdapterRequest:
    return adapter.AdapterRequest(
        job_id="var_1", stage="mutator", schema_version="1.1", workdir=str(tmp_path), payload=payload
    )


class FakeCommunicate:
    last: ClassVar[dict] = {}

    def __init__(self, text, voice, *, rate="+0%", boundary="SentenceBoundary"):
        FakeCommunicate.last = {"text": text, "voice": voice, "rate": rate, "boundary": boundary}

    async def stream(self):
        yield {"type": "audio", "data": b"ID3fake-mp3"}
        yield {"type": "WordBoundary", "offset": 1_000_000, "duration": 4_000_000, "text": "Привіт"}
        yield {"type": "audio", "data": b"more"}
        yield {"type": "WordBoundary", "offset": 6_000_000, "duration": 3_000_000, "text": "світ"}


def test_word_boundaries_become_milliseconds(monkeypatch, tmp_path: Path) -> None:
    monkeypatch.setitem(sys.modules, "edge_tts", types.SimpleNamespace(Communicate=FakeCommunicate))
    monkeypatch.setattr(adapter, "probe_ms", lambda p: 1250)
    res = adapter.process_request(_req(tmp_path, text="  Привіт   світ ", language="uk-UA"))
    assert res.ok is True, res.error_reason
    assert FakeCommunicate.last == {
        "text": "Привіт світ",
        "voice": "uk-UA-OstapNeural",
        "rate": "+0%",
        "boundary": "WordBoundary",
    }
    words = json.loads(Path(res.data["words_path"]).read_text(encoding="utf-8"))
    assert words == [
        {"start_ms": 100, "end_ms": 500, "word": "Привіт"},
        {"start_ms": 600, "end_ms": 900, "word": "світ"},
    ]
    assert Path(res.data["audio_path"]).read_bytes() == b"ID3fake-mp3more"
    assert res.data["duration_ms"] == 1250 and not list(tmp_path.glob("*.part.*"))


def test_brand_voice_overrides_language_default() -> None:
    assert adapter.pick_voice({"voice": "en-GB-RyanNeural", "language": "uk-UA"}) == "en-GB-RyanNeural"
    assert adapter.pick_voice({"language": "pl-PL"}) == "pl-PL-MarekNeural"
    assert adapter.pick_voice({"language": "xx"}) == "en-US-AndrewNeural"


def test_service_error_is_transient_and_cleans_part(monkeypatch, tmp_path: Path) -> None:
    class Broken(FakeCommunicate):
        async def stream(self):
            raise ConnectionError("edge-tts websocket closed")
            yield  # pragma: no cover

    monkeypatch.setitem(sys.modules, "edge_tts", types.SimpleNamespace(Communicate=Broken))
    res = adapter.process_request(_req(tmp_path, text="hello"))
    assert res.ok is False and res.error_code == "TRANSIENT_ERROR"
    assert not list(tmp_path.glob("*.part.*"))


def test_empty_text_is_invalid(tmp_path: Path) -> None:
    res = adapter.process_request(_req(tmp_path, text="   "))
    assert res.ok is False and res.error_code == "INVALID_MEDIA"


def test_stdin_protocol_subprocess_dry_run(tmp_path: Path) -> None:
    req = _req(tmp_path, text="Привіт", language="uk")
    req.dry_run = True
    proc = subprocess.run(
        [sys.executable, str(Path(__file__).resolve().parents[1] / "main.py")],
        input=req.model_dump_json().encode("utf-8"),
        capture_output=True,
        check=False,
    )
    lines = [json.loads(x) for x in proc.stdout.decode("utf-8").splitlines()]
    assert proc.returncode == 0 and lines[-1]["type"] == "result" and lines[-1]["data"]["voice"] == "uk-UA-OstapNeural"
