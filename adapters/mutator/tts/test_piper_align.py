"""Tests for Piper phoneme-level word alignment, VAD recalculation, and graceful fallback."""

from __future__ import annotations

import sys
from pathlib import Path
from types import SimpleNamespace

import pytest

sys.path.insert(0, str(Path(__file__).resolve().parent))
import local_tts
import piper_align
from uk_text import number_words, speakable

MODELS_DIR = Path(__file__).resolve().parents[3] / "tools" / "models" / "piper"
TEST_MODELS = [
    ("en_US-lessac-medium", "Hello world! This is a quick test of phoneme timestamps."),
    ("en_GB-cori-medium", "Good morning everyone! Today we build something remarkably crisp."),
    ("de_DE-thorsten-medium", "Hallo Welt! Das ist ein schneller Test für genaue Zeitstempel."),
    ("fr_FR-siwis-medium", "Bonjour le monde! Ceci est un test rapide pour les sous-titres."),
]


def _al(phoneme: str, num_samples: int) -> SimpleNamespace:
    return SimpleNamespace(phoneme=phoneme, num_samples=num_samples)


def test_map_phoneme_alignments_exact_samples():
    # sample_rate = 1000 so 1 sample == 1 ms
    alignments = [
        _al("^", 50),
        _al("h", 40),
        _al("i", 60),
        _al(" ", 30),
        _al("t", 50),
        _al("h", 30),
        _al("e", 40),
        _al("r", 30),
        _al("e", 70),
        _al("!", 20),
        _al("$", 80),
    ]
    words = piper_align.map_phoneme_alignments(
        "Hi there!", alignments, sample_rate=1000, start_ms=100.0, audio_duration_ms=500.0
    )
    assert words == [
        {"start_ms": 150, "end_ms": 250, "word": "Hi"},
        {"start_ms": 280, "end_ms": 520, "word": "there"},
    ]


def test_map_phoneme_alignments_skips_standalone_punctuation_group():
    alignments = [
        _al("^", 10),
        _al("o", 100),
        _al("k", 100),
        _al(" ", 20),
        _al(",", 50),
        _al(" ", 20),
        _al("g", 100),
        _al("o", 100),
        _al("$", 10),
    ]
    words = piper_align.map_phoneme_alignments("Ok , go", alignments, sample_rate=1000, start_ms=0.0, audio_duration_ms=510.0)
    assert words == [
        {"start_ms": 10, "end_ms": 210, "word": "Ok"},
        {"start_ms": 300, "end_ms": 500, "word": "go"},
    ]


def test_map_phoneme_alignments_returns_none_on_mismatch():
    alignments = [_al("^", 10), _al("h", 50), _al("i", 50), _al("$", 10)]
    assert piper_align.map_phoneme_alignments("Hi there", alignments, sample_rate=1000) is None
    assert piper_align.map_phoneme_alignments("Hi", alignments, sample_rate=0) is None
    assert piper_align.map_phoneme_alignments("", alignments, sample_rate=1000) is None
    assert piper_align.map_phoneme_alignments("Hi", [{"phoneme": "h", "num_samples": -5}], sample_rate=1000) is None
    assert piper_align.map_phoneme_alignments("Hi", [{"bad": "entry"}], sample_rate=1000) is None


def test_expose_duration_output_graceful_fallback_on_malformed_graph(tmp_path: Path):
    bad = tmp_path / "broken.onnx"
    bad.write_bytes(b"not a valid onnx protobuf")
    assert piper_align.expose_duration_output(bad) is None
    assert piper_align.expose_duration_output(tmp_path / "missing.onnx") is None

    # Valid ONNX graph with no Ceil / duration tensor -> returns None cleanly.
    onnx = pytest.importorskip("onnx")
    graph = onnx.helper.make_graph(
        [onnx.helper.make_node("Identity", ["x"], ["y"])],
        "no_ceil",
        [onnx.helper.make_tensor_value_info("x", onnx.TensorProto.FLOAT, [1])],
        [onnx.helper.make_tensor_value_info("y", onnx.TensorProto.FLOAT, [1])],
    )
    model = onnx.helper.make_model(graph, opset_imports=[onnx.helper.make_opsetid("", 17)])
    no_ceil = tmp_path / "no_ceil.onnx"
    onnx.save(model, str(no_ceil))
    assert piper_align.expose_duration_output(no_ceil) is None


def test_recalculate_after_vad_monotone_and_non_negative():
    words = [
        {"start_ms": 100, "end_ms": 400, "word": "Hello"},
        {"start_ms": 1200, "end_ms": 1500, "word": "world"},
        {"start_ms": 2300, "end_ms": 2600, "word": "again"},
    ]
    # Output timeline cuts:
    # 1) cut 500 ms starting at orig 500 ms (out_pos=500, removed=500)
    # 2) cut 400 ms starting at orig 1700 ms (out_pos=1200, removed=400)
    cuts_out = [[500, 500], [1200, 400]]
    shifted = piper_align.recalculate_after_vad(words, cuts_out, new_duration_ms=1750)
    assert shifted == [
        {"start_ms": 100, "end_ms": 400, "word": "Hello"},
        {"start_ms": 700, "end_ms": 1000, "word": "world"},
        {"start_ms": 1400, "end_ms": 1700, "word": "again"},
    ]
    last_end = 0
    for item in shifted:
        assert 0 <= last_end <= item["start_ms"] < item["end_ms"] <= 1750
        last_end = item["end_ms"]


def test_recalculate_after_vad_edge_cases():
    assert piper_align.recalculate_after_vad([], [[100, 50]]) == []
    words = [{"start_ms": 50, "end_ms": 200, "word": "One"}, {"start_ms": 220, "end_ms": 400, "word": "two"}]
    assert piper_align.recalculate_after_vad(words, []) == words
    # Cut overlapping a word boundary still yields monotone non-negative timestamps.
    shifted = piper_align.recalculate_after_vad(words, [[100, 150]], new_duration_ms=300)
    assert 0 <= shifted[0]["start_ms"] < shifted[0]["end_ms"] <= shifted[1]["start_ms"] < shifted[1]["end_ms"] <= 300


def test_speak_falls_back_to_distribute_words_when_alignment_unavailable():
    class FakeChunk:
        sample_rate = 1000
        audio_int16_bytes = b"\x01\x00" * 400
        phoneme_alignments = None

    class FakeVoice:
        def synthesize(self, text, syn_config=None, include_alignments=False):
            return [FakeChunk()]

    pcm, words, rate = local_tts._speak(FakeVoice(), ["Hello world."], 1.0, None)
    assert rate == 1000 and len(pcm) > 0
    assert words[0]["start_ms"] == 0
    assert [w["word"] for w in words] == ["Hello", "world"]
    assert words[0]["end_ms"] <= words[1]["start_ms"] < words[1]["end_ms"] <= 400


@pytest.mark.parametrize(("model_name", "text"), TEST_MODELS)
def test_real_piper_models_produce_monotone_alignments(tmp_path: Path, model_name: str, text: str):
    model = MODELS_DIR / f"{model_name}.onnx"
    if not model.is_file():
        pytest.skip(f"model not installed: {model_name}")

    voice = piper_align.load_aligned_voice(model)
    sentences = [s.strip() for s in local_tts.SENTENCE_SPLIT.split(text) if s.strip()]
    # Verify raw alignment works directly on every installed model (not just fallback).
    for sent in sentences:
        chunks = piper_align.synthesize_sentence(voice, sent)
        assert chunks and all(c.phoneme_alignments for c in chunks), f"{model_name}: missing phoneme alignments"
        dur_ms = sum(len(c.audio_int16_bytes) for c in chunks) / 2 / chunks[0].sample_rate * 1000
        aligned = piper_align.align_chunks(sent, chunks, 0.0, dur_ms)
        assert aligned and len(aligned) > 0, f"{model_name}: align_chunks returned None for {sent!r}"

    # Verify full end-to-end synthesize_local output is monotone and within [0, duration_ms].
    out_wav = tmp_path / f"{model_name}.wav"
    words, duration_ms = local_tts.synthesize_local(text, model, out_wav)
    assert out_wav.is_file() and duration_ms > 0 and words
    assert words[0]["start_ms"] == 0
    last_end = 0
    for w in words:
        assert w["word"].strip()
        assert 0 <= last_end <= w["start_ms"] < w["end_ms"] <= duration_ms, f"{model_name}: bad {w} for {duration_ms}"
        last_end = w["end_ms"]


def test_ukrainian_text_keeps_every_word_audible():
    assert speakable("Чому Марс — «червоний»?") == "чому марс — червоний?"
    assert speakable("П’ять") == "п'ять"
    assert " ".join(number_words(1996)) == "тисяча дев'ятсот дев'яносто шість"
    assert " ".join(number_words(2_021_000)) == "два мільйони двадцять одна тисяча"
    assert " ".join(number_words(12_000)) == "дванадцять тисяч"
    assert speakable("GTA 6 коштує $70, або 5%.") == "джі-ті-ей шість коштує сімдесят-доларів, або п'ять-відсотків."
    assert speakable("Tesla у 2,5 раза") == "тесла у два-кома-п'ять раза"
    # One written word is one spoken word: otherwise the timestamps are only estimated.
    for text in ("NASA у 1996 році", "COVID-19 і GTA 6", "Ціна 5% — це $70"):
        assert len(speakable(text).replace("— ", "").split()) == len(text.replace("— ", "").split())


def test_text_voice_receives_only_known_characters():
    seen: list[str] = []
    voice = SimpleNamespace(
        config=SimpleNamespace(phoneme_type="text"),
        synthesize=lambda text, cfg, include_alignments: seen.append(text) or [],
    )
    piper_align.synthesize_sentence(voice, "Марс 4")
    voice.config.phoneme_type = "espeak"
    piper_align.synthesize_sentence(voice, "Mars 4")
    assert seen == ["марс чотири", "Mars 4"]


def test_real_ukrainian_voice_skips_nothing(tmp_path, caplog):
    model = MODELS_DIR / "uk_UA-ukrainian_tts-medium.onnx"
    if not model.is_file():
        pytest.skip("Ukrainian Piper voice is not installed")
    voice = piper_align.load_aligned_voice(model)
    text = "У 1996 році ракета Ariane 5 вибухнула за 37 секунд."
    chunks = piper_align.synthesize_sentence(voice, text)
    duration = sum(len(c.audio_int16_bytes) for c in chunks) / 2 / chunks[0].sample_rate * 1000
    words = piper_align.align_chunks(text, chunks, 0, duration)
    assert "Missing phoneme" not in caplog.text
    assert [w["word"] for w in words] == ["У", "1996", "році", "ракета", "Ariane", "5", "вибухнула", "за", "37", "секунд"]
