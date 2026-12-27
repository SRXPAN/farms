"""Word times measured on the sound of a sentence. Tones instead of a voice."""

import sys
from itertools import pairwise
from pathlib import Path

import numpy as np

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))

import sound

RATE = 24000


def _pcm(*parts):
    """(milliseconds, loud) one after another."""
    out = []
    for ms, loud in parts:
        n = RATE * ms // 1000
        out.append(np.sin(np.arange(n) * 0.1) * 0.3 if loud else np.zeros(n))
    return np.concatenate(out).astype(np.float32)


def test_words_fill_the_speech_and_not_the_silence_around_it():
    got = sound.words_on("One two three.", 1000, _pcm((200, False), (1200, True), (400, False)), RATE)
    assert [w["word"] for w in got] == ["One", "two", "three"]
    assert abs(got[0]["start_ms"] - 1200) <= 10 and abs(got[-1]["end_ms"] - 2400) <= 10


def test_a_comma_falls_on_the_heard_pause():
    # Letters alone would put the border at 900 ms, the voice has slowed down on the first word.
    got = sound.words_on("Yes, everything changes tomorrow", 0, _pcm((700, True), (300, False), (1500, True)), RATE)
    assert abs(got[0]["end_ms"] - 700) <= 10 and abs(got[1]["start_ms"] - 1000) <= 10
    assert all(a["end_ms"] <= b["start_ms"] for a, b in pairwise(got))


def test_a_short_stop_inside_a_word_is_not_a_pause():
    got = sound.words_on("Abacadabra now", 0, _pcm((400, True), (60, False), (900, True)), RATE)
    assert len(got) == 2 and got[0]["end_ms"] > 700


def test_silence_or_a_scrap_of_sound_leaves_the_letters_to_decide():
    assert sound.words_on("One two", 0, np.zeros(RATE, np.float32), RATE) == []
    assert sound.words_on("One two three four five", 0, _pcm((100, True), (900, False)), RATE) == []
    assert sound.words_on("...", 0, _pcm((500, True)), RATE) == []
