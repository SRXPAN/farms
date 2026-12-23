"""Offline locale routing, voice archives, phonemes and CPU failover."""

import json
import sys
from pathlib import Path
from types import SimpleNamespace
from zipfile import ZipFile

import numpy as np
import pytest

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import edge
import kokoro_tts
import local_tts
import main
from protocol import AdapterRequest


def request(folder, lang, provider="local", **payload):
    return AdapterRequest(
        job_id="test_locale",
        stage="mutator",
        schema_version="1.1",
        workdir=str(folder),
        payload={
            "text": "Bonjour Paris.",
            "language": lang,
            "provider": provider,
            "kokoro_models_dir": str(folder),
            "local_models_dir": str(folder),
            "vad_trim": False,
            **payload,
        },
    )


def archive(folder, *voices):
    (folder / "kokoro-v1.0.onnx").write_bytes(b"stub")
    path = folder / "voices-v1.0.bin"
    with ZipFile(path, "w") as z:
        for voice in voices:
            z.writestr(voice + ".npy", b"stub")
    return path


def piper_files(folder, name):
    for suffix in (".onnx", ".onnx.json"):
        (folder / (name + suffix)).write_bytes(b"stub")


@pytest.mark.parametrize(
    "lang,first,second",
    [
        ("en-GB", "en-GB-RyanNeural", "en-GB-SoniaNeural"),
        ("EN_gb", "en-GB-RyanNeural", "en-GB-SoniaNeural"),
        ("de-DE", "de-DE-ConradNeural", "de-DE-KatjaNeural"),
        ("fr-FR", "fr-FR-HenriNeural", "fr-FR-DeniseNeural"),
    ],
)
def test_edge_locale_override_and_pool_order(lang, first, second):
    assert edge.voice_candidates("", lang) == [first, second]
    assert edge.voice_candidates(second, lang) == [second, first]


@pytest.mark.parametrize(
    "lang,field,voice",
    [
        ("en-GB", "voice", "en-US-AndrewNeural"),
        ("en-US", "voice", "en-GB-RyanNeural"),
        ("en_GB", "local_voice", "af_heart"),
        ("en-GB", "voice", "en_US-lessac-medium"),
        ("en-US", "local_voice", "bf_emma"),
        ("de-DE", "voice", "ff_siwis"),
        ("fr-FR", "local_voice", "bm_george"),
        ("fr-FR", "local_voice", "fr_FR-../other"),
    ],
)
def test_wrong_locale_rejected_before_io(tmp_path, lang, field, voice):
    result = main.process_request(request(tmp_path, lang, **{field: voice}))
    assert not result.ok and result.error_code == "INVALID_MEDIA"
    assert not list(tmp_path.iterdir())


@pytest.mark.parametrize(
    "lang,name",
    [
        ("en-US", "en_US-lessac-medium"),
        ("en_GB", "en_GB-cori-medium"),
        ("de-DE", "de_DE-thorsten-medium"),
        ("fr-FR", "fr_FR-siwis-medium"),
        ("uk-UA", "uk_UA-ukrainian_tts-medium"),
        ("pl-PL", "pl_PL-darkman-medium"),
        ("es-ES", "es_ES-sharvard-medium"),
    ],
)
def test_piper_model_by_locale(tmp_path, lang, name):
    piper_files(tmp_path, name)
    model = local_tts.model_path(tmp_path, lang)
    assert model.stem == name and local_tts.model_path(tmp_path, lang, name) == model


@pytest.mark.parametrize(
    "lang,voice,phonemes,scenes",
    [
        ("en-GB", "bf_emma", "en-gb", ["The garden.", "Autumn colours."]),
        ("en_GB", "bm_george", "en-gb", ["The garden.", "Autumn colours."]),
        ("fr-FR", "ff_siwis", "fr-fr", ["À Paris.", "L’été commence."]),
    ],
)
def test_studio_local_id_preserves_voice_phonemes_and_text(tmp_path, monkeypatch, lang, voice, phonemes, scenes):
    archive(tmp_path, "af_heart", "bf_alice", "bm_george", "bf_emma", "ff_siwis")
    calls = []

    def create(text, *, voice, speed, lang):
        calls.append((text, voice, speed, lang))
        return np.ones(12000), 24000

    synth = kokoro_tts.synthesize_kokoro

    def factory(*args):
        return SimpleNamespace(create=create)

    monkeypatch.setattr(kokoro_tts, "synthesize_kokoro", lambda *a, **kw: synth(*a, **kw, engine_factory=factory))
    result = main.process_request(request(tmp_path, lang, scenes=scenes, voice=voice, local_voice=voice, rate="+5%"))
    assert result.ok, result.error_reason
    assert calls == [(s, voice, 1.05, phonemes) for s in scenes]
    assert result.data["engine"] == "kokoro" and result.data["voice"] == voice
    assert result.data["scene_word_counts"] == [2, 2]
    words = json.loads(Path(result.data["words_path"]).read_text(encoding="utf-8"))
    assert [item["word"] for item in words] == [w.strip(".") for s in scenes for w in s.split()]
    assert words[2]["break_before"] and words[2]["start_ms"] == 500 + local_tts.PAUSE_MS


def test_kokoro_selects_only_installed_regional_voices(tmp_path):
    voices = archive(tmp_path, "af_heart", "bm_lewis", "ff_other")
    assert kokoro_tts.pick_voice("", "en-GB", voices) == "bm_lewis"
    with pytest.raises(FileNotFoundError):
        kokoro_tts.pick_voice("bf_emma", "en-GB", voices)
    with pytest.raises(FileNotFoundError):
        kokoro_tts.pick_voice("", "fr-FR", voices)
    with pytest.raises(ValueError):
        kokoro_tts.pick_voice("af_heart", "en-GB", voices)


@pytest.mark.parametrize(
    "lang,model",
    [("en-GB", "en_GB-cori-medium"), ("fr-FR", "fr_FR-siwis-medium"), ("de-DE", "de_DE-thorsten-medium")],
)
def test_edge_down_and_kokoro_missing_uses_local_piper_only(tmp_path, monkeypatch, lang, model):
    archive(tmp_path, "af_heart")
    piper_files(tmp_path, "en_US-lessac-medium")
    piper_files(tmp_path, model)
    tried = []

    async def down(text, voice, rate, out):
        tried.append(voice)
        raise ConnectionError("offline")

    def piper(path):
        assert path.stem == model
        chunk = SimpleNamespace(sample_rate=16000, audio_int16_bytes=b"\x10\x00" * 16000)
        return SimpleNamespace(synthesize=lambda *args: [chunk])

    monkeypatch.setattr(edge, "synthesize", down)
    monkeypatch.setattr(local_tts, "_load_voice", piper)
    monkeypatch.setattr(kokoro_tts, "synthesize_kokoro", lambda *a, **kw: pytest.fail("no regional voice"))
    selected = edge.voice_candidates("", lang)[1]
    result = main.process_request(request(tmp_path, lang, provider="auto", voice=selected, local_voice=selected))
    assert result.ok, result.error_reason
    assert tried == edge.voice_candidates(selected, lang)
    assert result.data["engine"] == "piper" and result.data["voice"] == model


@pytest.mark.parametrize(
    "locale,force_piper,expected",
    [
        ("en-GB", False, "bm_lewis"),
        ("en-GB", True, "en_GB-cori-medium"),
        ("en-US", False, "af_heart"),
        ("de-DE", False, "de_DE-thorsten-medium"),
        ("fr-FR", False, "ff_siwis"),
        ("fr-FR", True, "fr_FR-siwis-medium"),
    ],
)
def test_dry_run_uses_requested_engine_and_installed_locale(tmp_path, locale, force_piper, expected):
    archive(tmp_path, "af_heart", "bm_lewis", "ff_siwis")
    req = request(tmp_path, locale, local_engine="piper" if force_piper else "")
    req.dry_run = True
    result = main.process_request(req)
    assert result.ok and result.data["voice"] == expected
    assert not list(tmp_path.glob("*.wav"))


def test_uk_never_falls_back_to_installed_us_weights(tmp_path, monkeypatch):
    archive(tmp_path, "af_heart")
    piper_files(tmp_path, "en_US-lessac-medium")
    monkeypatch.setattr(local_tts, "_load_voice", lambda path: pytest.fail("US Piper should not run"))
    monkeypatch.setattr(kokoro_tts, "synthesize_kokoro", lambda *a, **kw: pytest.fail("US Kokoro should not run"))
    result = main.process_request(request(tmp_path, "en-GB"))
    assert not result.ok and result.error_code == "TRANSIENT_ERROR"
    assert "en_GB-cori-medium" in result.error_reason
    with pytest.raises(FileNotFoundError):
        local_tts.model_path(tmp_path, "en-GB", "en_US-lessac-medium")


def test_retired_piper_voice_cannot_be_selected_even_if_installed(tmp_path):
    piper_files(tmp_path, "en_GB-alan-medium")
    with pytest.raises(ValueError, match="Cori"):
        local_tts.model_path(tmp_path, "en-GB", "en_GB-alan-medium")
    req = request(tmp_path, "en-GB")
    req.payload["local_voice"] = "en_GB-alan-medium"
    result = main.process_request(req)
    assert not result.ok and "Cori" in result.error_reason
