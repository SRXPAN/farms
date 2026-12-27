"""What the story asks of the montage: where the music rises, where a cut is felt and what the text may not hide."""

import re
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))

import covers
from mixer import envelope, mix_audio
from polish import accents, bed, punch_ins

HOOK = {"hold": 0.7, "accent": True, "music": 1.0}
CALM = {"hold": 1.4, "accent": False, "music": 0.8}
PEAK = {"hold": 0.8, "accent": True, "music": 1.2}


def _scenes(*beats, ms=4000):
    return [{"duration_ms": ms, "beat": b} for b in beats]


def _volume(expr, t):
    """The same line the audio filter follows."""
    text = re.search(r"volume='([^']+)'", expr).group(1)
    return eval(text, {"clip": lambda v, a, b: max(a, min(b, v)), "t": t})


def test_only_turns_of_the_story_are_felt():
    assert accents(_scenes(HOOK, CALM, PEAK, CALM)) == [8.0]
    assert accents([{"duration_ms": 1000}] * 3) is None  # a story without a plan keeps its old look
    assert accents(_scenes(CALM, CALM)) == []  # planned and calm


def test_music_follows_the_plot_softly_and_ends():
    levels = bed(_scenes(HOOK, CALM, CALM, PEAK))
    assert levels == [(0.0, 1.0), (4.0, 0.8), (12.0, 1.2)]
    line = envelope(0.2, levels, 16)
    assert [round(_volume(line, t), 3) for t in (0, 3, 4, 6, 11, 13, 15)] == [0.2, 0.2, 0.18, 0.16, 0.16, 0.24, 0.24]
    assert "afade=t=out:st=14.800:d=1.200" in line
    assert bed([{"duration_ms": 1000}]) == [] and envelope(0.2, [], 16) == "volume=0.20"


def test_music_lies_under_the_voice_and_no_file_adds_no_sound():
    cmd, graph = [], []
    mix_audio(cmd, graph, 3, "m.mp3", None, [4.0], levels=[(0.0, 1.0)], total=12)
    assert any("sidechaincompress" in g for g in graph) and graph[-1].startswith("[voice][duck]amix")
    cmd, graph = [], []
    mix_audio(cmd, graph, 3, None, None, [4.0])
    assert cmd == [] and len(graph) == 1 and "amix" not in graph[0]


def test_a_calm_scene_holds_its_frame_longer():
    fast, slow = punch_ins(_scenes(HOOK, CALM, ms=6000), [], 3)
    assert len(fast) > len(slow)


def test_text_over_a_face_or_a_card_is_reported_once_per_shot(monkeypatch):
    face = (430.0, 1250.0, 200.0, 200.0)
    monkeypatch.setattr(covers, "faces_of", lambda *a: [face])
    boxes = [{"start": 0, "end": 900, "text": "up", "width": 700, "rows": 2, "size": 68, "margin": 500},
             {"start": 900, "end": 1900, "text": "again", "width": 700, "rows": 2, "size": 68, "margin": 500},
             {"start": 2000, "end": 3000, "text": "drawn", "width": 700, "rows": 1, "size": 68, "margin": 500}]
    scenes = [{"duration_ms": 2000}, {"duration_ms": 2000, "scene": 2}]
    framings = [{"mode": "crop"}, {"mode": "drawn"}]
    got = covers.covers(boxes, scenes, framings, [{"scene": 2, "box": [70, 1000, 300, 500], "graphic_box": [70, 300, 900, 400]}], Path())
    assert got == [{"at_ms": 0, "text": "up"}]
    low = [{"scene": 2, "box": None, "graphic_box": [70, 1330, 900, 100]}]
    assert covers.covers(boxes, scenes, framings, low, Path())[1] == {"at_ms": 2000, "text": "drawn"}
