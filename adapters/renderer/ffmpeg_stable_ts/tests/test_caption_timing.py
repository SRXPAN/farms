"""Verify karaoke against the timestamps produced by multi-scene TTS."""

import sys
from pathlib import Path

import pytest

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))

from ass_builder import build_ass
from multi_scene import words_transcript


def _dialogues(words):
    ass = build_ass(words_transcript(words), 0, 10.0)
    return [line for line in ass.splitlines() if line.startswith("Dialogue: 0,")]


@pytest.mark.parametrize(
    "count, expected", [(1, [1]), (4, [4]), (5, [3, 2]), (6, [4, 2]), (8, [4, 4]), (9, [4, 3, 2])]
)
def test_last_short_word_stays_with_its_phrase(count, expected):
    words = [{"word": str(i), "start_ms": 200 * i, "end_ms": 200 * i + 180} for i in range(count)]
    words.append({"word": "Next", "start_ms": 200 * count, "end_ms": 200 * count + 170, "break_before": True})
    lines = _dialogues(words)
    assert [line.count(r"\kf") for line in lines] == [*expected, 1]
    assert lines[-1].endswith("}Next")


def test_karaoke_follows_absolute_centiseconds_including_gaps():
    words = [
        {"word": "Now", "start_ms": 2548, "end_ms": 2815},
        {"word": "follow", "start_ms": 2831, "end_ms": 3141},
        {"word": "the", "start_ms": 3168, "end_ms": 3346},
        {"word": "other", "start_ms": 3361, "end_ms": 3628},
        {"word": "side", "start_ms": 3651, "end_ms": 3873},
    ]
    first, second = _dialogues(words)
    assert "0:00:02.54,0:00:03.34" in first
    assert first.endswith(r"{\kf29}Now {\kf33}follow {\kf18}the")
    assert "0:00:03.36,0:00:03.87" in second
    assert second.endswith(r"{\kf29}other {\kf22}side")


def test_half_second_of_silence_starts_new_caption():
    first, second = _dialogues([
        {"word": "Pause", "start_ms": 100, "end_ms": 400},
        {"word": "Continue", "start_ms": 900, "end_ms": 1300},
    ])
    assert first.endswith(r"{\kf30}Pause")
    assert second.endswith(r"{\kf40}Continue")
