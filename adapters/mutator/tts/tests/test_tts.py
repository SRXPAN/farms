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
    res = adapter.process_request(_req(tmp_path, text="hello", provider="edge"))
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


def test_cleaning_and_split_boundaries():
    from text_clean import clean_text, scene_counts

    assert (
        clean_text("## **Привіт** 👩‍💻  [світ](https://site.test) !\n-   Далі <b>текст</b>.")
        == "Привіт світ! Далі текст."
    )
    assert clean_text("🎥 🚀 #️⃣") == ""
    assert clean_text("Cześć,  ¿qué tal?") == "Cześć, qué tal?"
    words = [{"word": w} for w in ["G", "T", "A", "6", "is", "here"]]
    assert scene_counts(["GTA 6", "is here"], words) == [4, 2]


def test_pool_recovers_after_partial_audio(tmp_path, monkeypatch):
    import edge

    seen = []

    async def flaky(text, voice, rate, path):
        seen.append(voice)
        if len(seen) == 1:
            path.write_bytes(b"partial")
            raise ConnectionError("close code 1006")
        assert not path.exists()
        path.write_bytes(b"complete")
        return [{"word": "Hi", "start_ms": 1, "end_ms": 200}]

    monkeypatch.setattr(edge, "synthesize", flaky)
    monkeypatch.setattr(adapter, "probe_ms", lambda _: 250)
    for lang in ["en-US", "uk-UA", "pl-PL", "es-ES"]:
        seen.clear()
        pool = edge.voice_candidates("", lang)
        result = adapter.process_request(_req(tmp_path, provider="edge", text="Hi", language=lang))
        assert result.ok and seen == pool[:2] and result.data["voice"] == pool[1]
        assert Path(result.data["audio_path"]).read_bytes() == b"complete"


def test_auto_to_cpu_contract(tmp_path, monkeypatch, capsys):
    import edge
    import local_tts

    seen = []

    async def down(text, voice, rate, path):
        seen.append(voice)
        raise ConnectionError("NoAudioReceived")

    class Voice:
        def synthesize(self, text):
            yield types.SimpleNamespace(sample_rate=16000, audio_int16_bytes=b"\x01\x00" * 16000)

    monkeypatch.setattr(edge, "synthesize", down)
    monkeypatch.setattr(local_tts, "model_path", lambda *args: Path("test.onnx"))
    monkeypatch.setattr(local_tts, "_load_voice", lambda path: Voice())
    for provider in ["auto", "local"]:
        seen.clear()
        req = _req(tmp_path, provider=provider, language="uk-UA", scenes=["**Добрий** день 🎬", "Ще раз"])
        result = adapter.process_request(req)
        assert result.ok and result.data["engine"] == "piper"
        assert seen == (edge.voice_candidates("", "uk-UA") if provider == "auto" else [])
        assert result.data["scene_word_counts"] == [2, 2]
        words = json.loads(Path(result.data["words_path"]).read_text(encoding="utf-8"))
        assert [w["word"] for w in words] == ["Добрий", "день", "Ще", "раз"]
        assert words[2]["start_ms"] == 1180
        adapter.validate_words(words, result.data["duration_ms"])
        assert Path(result.data["audio_path"]).read_bytes()[:4] == b"RIFF"
        assert ("WARN:" in capsys.readouterr().out) == (provider == "auto")


def test_reject_bad_word_times():
    import pytest

    for start, end in [(-1, 10), (1, 1), (10, 300)]:
        with pytest.raises(ValueError):
            adapter.validate_words([{"word": "a", "start_ms": start, "end_ms": end}], 200)


def test_sentence_and_scene_breaks_survive_missing_edge_punctuation():
    from text_clean import mark_sentences, scene_counts

    scenes = ["Luxury vacation destination. The brochures", "When the sun sets! Next"]
    words = [{"word": w} for w in ["Luxury", "vacation", "destination", "The", "brochures", "When", "the", "sun", "sets", "Next"]]
    mark_sentences(scenes, scene_counts(scenes, words), words)
    assert [w["word"] for w in words if w.get("break_before")] == ["The", "When", "Next"]
