"""Verify karaoke against the timestamps produced by multi-scene TTS."""

import json
import sys
from itertools import pairwise
from pathlib import Path
from types import SimpleNamespace

import numpy as np
import pytest

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))

import lipsync
import preview
from ass_builder import build_ass
from captions import Word, _fit, compose, report
from multi_scene import words_transcript


def _dialogues(words):
    ass = build_ass(words_transcript(words), 0, 10.0)
    return [line for line in ass.splitlines() if line.startswith("Dialogue: 0,")]


def _spoken(text, ms=280, gap=20, start=0):
    out = []
    for k, w in enumerate(text.split()):
        at = start + k * (ms + gap)
        out.append(Word(at, at + ms, w))
    return out


def _texts(blocks):
    return [b.text for b in blocks]


def _breaks(text, **kw):
    return " / ".join(_texts(compose(_spoken(text, **kw), 60_000, "uk")))


def test_every_word_stays_once_and_in_order():
    text = "One two three. Four five six seven eight nine ten, eleven twelve! Thirteen"
    blocks = compose(_spoken(text), 60_000, "en")
    assert " ".join(w.text for b in blocks for w in [*b.words[:-1], b.last]) == text
    assert all(a.end <= b.start for a, b in pairwise(blocks)) and all(len(b.rows) <= 2 for b in blocks)


@pytest.mark.parametrize("together", [
    "24 серпня 2026", "120 км", "Рік Санчез", "у Франції", "5 мільйонів", "до осені",
])
def test_words_that_belong_together_share_a_caption(together):
    for lead in ("Рух відновлять", "Ми побачили там зовсім", "Це справді було дуже давно"):
        cut = _breaks(f"{lead} {together} після великого ремонту")
        assert together in cut, cut


def test_fast_speech_of_a_real_clip_has_no_flashes():
    data = json.loads((Path(__file__).parent / "fixtures" / "fast_speech.json").read_text(encoding="utf-8"))
    words = [Word(w["start_ms"], w["end_ms"], w["word"]) for w in data["words"]]
    blocks = compose(words, data["duration_ms"], "en", size=64)
    seen = report(blocks, "en", "Montserrat", 64, data["duration_ms"])
    # The grouping before it cut the same words into 29 captions, 13 of them shorter than half a second.
    assert seen["count"] == 24 and not seen["flashes"] and seen["overlaps"] == seen["late"] == seen["exceptions"] == 0
    assert seen["widest_px"] <= seen["room_px"] and seen["rows"] == 2 and seen["splits"] == []
    assert len(seen["fast"]) == 5 and seen["max_cps"] < 35  # the speaker is faster than people read, and it is said


def test_short_cry_may_flash_and_a_short_word_may_not():
    cry = [Word(0, 300, "Wait!"), Word(310, 900, "Another", True), Word(910, 1500, "scene")]
    seen = report(compose(cry, 1500, "en"), "en", "Montserrat", 68, 1500)
    assert seen["exceptions"] == 1 and not seen["flashes"]
    word = [Word(0, 300, "so"), Word(310, 900, "Another", True), Word(910, 1500, "scene")]
    seen = report(compose(word, 1500, "en"), "en", "Montserrat", 68, 1500)
    assert [f["ms"] for f in seen["flashes"]] == [310]


def test_long_german_word_is_hyphenated_inside_the_frame():
    words = _spoken("Die Donaudampfschifffahrtsgesellschaftskapitäne streiken", ms=900)
    blocks = compose(words, 10_000, "de")
    seen = report(blocks, "de", "Montserrat", 68, 10_000)
    assert seen["widest_px"] <= seen["room_px"] and "-" in " ".join(_texts(blocks))
    assert "".join(_texts(blocks)).replace("-", "").replace(" ", "") == "DieDonaudampfschifffahrtsgesellschaftskapitänestreiken"
    assert blocks[0].start == 0 and blocks[-1].words[-1].end == words[-1].end


def test_speech_and_screen_may_differ_while_the_mouth_follows_the_voice():
    words = [{"word": "0900", "shown": "09:00,", "say": "дев'ятої", "start_ms": 0, "end_ms": 700}]
    assert _dialogues(words)[0].endswith("}09:00")
    assert lipsync.by_spelling(words, np.ones(21)) != lipsync.by_spelling([words[0] | {"say": ""}], np.ones(21))


def test_karaoke_follows_absolute_centiseconds_including_gaps():
    words = [
        {"word": "Now", "start_ms": 2548, "end_ms": 2815},
        {"word": "follow", "start_ms": 2831, "end_ms": 3141},
        {"word": "the", "start_ms": 3168, "end_ms": 3346},
        {"word": "other", "start_ms": 3361, "end_ms": 3628},
        {"word": "side", "start_ms": 3651, "end_ms": 3873},
    ]
    line, = _dialogues(words)
    assert "0:00:02.54,0:00:03.93" in line  # one line of thought, held a little into the silence
    assert line.endswith(r"{\kf29}Now {\kf33}follow {\kf20}the {\kf29}other {\kf22}side") or r"\N" in line


def test_half_second_of_silence_starts_new_caption():
    first, second = _dialogues([
        {"word": "Pause", "start_ms": 100, "end_ms": 400},
        {"word": "Continue", "start_ms": 900, "end_ms": 1300},
    ])
    assert first.endswith(r"{\kf30}Pause")
    assert second.endswith(r"{\kf40}Continue")


def test_another_size_is_measured_without_a_render(tmp_path):
    path = Path(__file__).parent / "fixtures" / "fast_speech.json"
    data = json.loads(path.read_text(encoding="utf-8"))
    helper = SimpleNamespace(AdapterResult=lambda **k: SimpleNamespace(**k))

    def look(size, file):
        payload = {"words_path": str(file), "seconds": data["duration_ms"] / 1000, "language": "en", "sub_style": {"font": "Oswald-Bold", "size": size}}
        return preview.measure_captions(SimpleNamespace(payload=payload), helper)

    words = tmp_path / "words.json"
    assert not look(64, words).ok
    words.write_text(json.dumps(data["words"]), encoding="utf-8")
    small, big = (look(size, words).data["captions"] for size in (40, 96))
    assert small["count"] <= big["count"] and small["widest_px"] <= small["room_px"] and big["widest_px"] <= big["room_px"]


def test_abbreviations_stay_whole_and_long_words_break_at_a_syllable() -> None:
    text = "Im Museum hängt ein Schild, z. B. mit dem Wort Hochgeschwindigkeitszug. Dr. Weber liest es laut."
    words, at = [], 0
    for token in text.split():
        words.append(Word(at, at + 60 * len(token) + 120, token))
        at += 60 * len(token) + 130
    out = compose(words, at + 500, "de-DE", "Montserrat", 68)
    shown = [c.text for c in out]
    assert any("z. B." in t for t in shown) and any("Dr. Weber" in t for t in shown), shown
    assert report(out, "de-DE", "Montserrat", 68, at + 500)["splits"] == []
    parts = [w.text for w in _fit(Word(0, 2000, "Donaudampfschifffahrtsgesellschaft"), "Montserrat", 68)]
    assert parts == ["Donaudampfschiff-", "fahrtsgesellschaft"], parts
    end = compose([Word(0, 400, "Obst,"), Word(400, 600, "z."), Word(600, 900, "B.")], 2000, "de")
    assert end[-1].text == "Obst, z. B."
