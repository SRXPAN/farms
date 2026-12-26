from __future__ import annotations

import sys
import wave
from pathlib import Path

import numpy as np
import pytest

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))

import beats
from beats import RATE
from polish import punch_ins


def clicks(bpm: float, seconds: float, first: float = 0.2, noise: float = 0.02) -> np.ndarray:
    rng = np.random.default_rng(3)
    pcm = rng.standard_normal(int(seconds * RATE)).astype(np.float32) * noise
    hit = np.exp(-np.arange(1600) / 250) * rng.standard_normal(1600)
    for t in np.arange(first, seconds - 0.2, 60 / bpm):
        at = int(t * RATE)
        pcm[at:at + 1600] += hit.astype(np.float32) * 0.6
    return pcm


@pytest.mark.parametrize("bpm", [75, 96, 124, 150])
def test_steady_beat_is_found(bpm: float) -> None:
    pulse = beats.track(clicks(bpm, 30))
    assert pulse is not None and abs(pulse.bpm - bpm) < 2
    real = np.arange(0.2, 29, 60 / bpm)
    inner = pulse.beats[(pulse.beats > 2) & (pulse.beats < 28)]
    assert max(np.abs(real - b).min() for b in inner) < 0.04


def test_noise_and_drone_have_no_beat() -> None:
    noise = np.random.default_rng(5).standard_normal(30 * RATE).astype(np.float32) * 0.2
    t = np.arange(30 * RATE) / RATE
    assert beats.track(noise) is None
    assert beats.track((np.sin(2 * np.pi * 110 * t) * 0.3).astype(np.float32)) is None
    assert beats.track(np.zeros(30 * RATE, dtype=np.float32)) is None


def test_music_start_moves_so_cuts_meet_beats(tmp_path: Path) -> None:
    file = tmp_path / "loop.wav"
    pcm = clicks(120, 10, first=0.0, noise=0.005)
    with wave.open(str(file), "wb") as w:
        w.setnchannels(1)
        w.setsampwidth(2)
        w.setframerate(RATE)
        w.writeframes((np.clip(pcm, -1, 1) * 32767).astype("<i2").tobytes())
    cuts = [3.27, 6.77, 11.27, 15.77]  # all 0.27 s after a beat; the 10 s track has to loop
    got = beats.follow(str(file), 20, cuts)
    assert beats.on_beat(cuts, got["beats"]) == 4
    assert abs(float(got["skip"]) % 0.5 - 0.23) < 0.04


def test_cuts_move_to_beats_only_when_the_shot_is_long_enough() -> None:
    scenes = [{"duration_ms": 3100, "source_ms": 5000}, {"duration_ms": 2050, "source_ms": 5000},
              {"duration_ms": 2000, "source_ms": 2000}, {"duration_ms": 3000, "source_ms": 9000}]
    got = beats.nudge(scenes, [3.0, 5.0, 7.3])
    # First cut goes to 3.0; the second would stretch the third shot past its end; the third is too far away.
    assert [s["duration_ms"] for s in got] == [3000, 2150, 2000, 3000]
    assert sum(s["frames"] for s in got) == (10150 * 30 + 500) // 1000
    assert scenes[0]["duration_ms"] == 3100


def test_punch_in_prefers_a_beat_over_a_word() -> None:
    scenes, words = [{"duration_ms": 6000}], [{"start_ms": 3100}]
    assert punch_ins(scenes, words, 3) == [[93]]
    assert punch_ins(scenes, words, 3, [2.5, 2.9, 3.4]) == [[87]]
    assert punch_ins(scenes, words, 3, [0.5]) == [[93]]
