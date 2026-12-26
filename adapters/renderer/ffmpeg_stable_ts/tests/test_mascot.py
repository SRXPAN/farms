"""Mascot, lip sync, pace and key-word captions. Everything is synthetic and offline."""
import shutil
import sys
import wave
from pathlib import Path

import cv2
import numpy as np
import pytest

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import lipsync
import mascot
import polish
from ass_builder import build_ass

ROOT = Path(__file__).resolve().parents[4]
PACK = ROOT / "config" / "mascots" / "neko"
WORDS = [{"word": "Mama", "start_ms": 0, "end_ms": 600}, {"word": "42", "start_ms": 1200, "end_ms": 1800}]
needs_ffmpeg = pytest.mark.skipif(not shutil.which("ffmpeg"), reason="ffmpeg required")


def test_mouth_follows_spelling_and_rests_in_silence():
    level = np.ones(60)
    level[18:36] = 0
    track = lipsync.by_spelling(WORDS, level)
    assert track[0] == "A" and "D" in track[:18]
    assert set(track[18:36]) == {"X"}
    assert track[36] == "C"  # digits have no letters but are spoken
    assert lipsync.word_shapes("щось") and lipsync.word_shapes("été") == "CBC"


def test_plan_greets_points_and_says_goodbye():
    scenes = [{"start_ms": i * 2000, "end_ms": (i + 1) * 2000, "mood": m, "text": t}
              for i, (m, t) in enumerate([("calm", "Hi"), ("epic", "Wow"), ("flat", "5 cars"), ("calm", "Bye")])]
    pose, eyes, _ = mascot.plan(240, scenes, "seed")
    assert [pose[f] for f in (5, 65, 125, 185)] == ["wave", "cheer", "point", "wave"]
    assert pose[59] == "idle" and "closed" in eyes
    assert mascot.plan(240, scenes, "seed")[1] == eyes


@pytest.mark.parametrize("width", [216, 410, 486])
@pytest.mark.parametrize("side", ["left", "right"])
def test_mascot_stays_inside_the_frame_and_above_subtitles(width, side):
    x, y = mascot.position(width, side, 28, 68)
    cw, ch = mascot.canvas(width)
    k = width / mascot.W
    half = width * mascot.HOOK_SCALE / 2
    centre = x + cw / 2
    assert centre - half >= 0 and centre + half <= 1080
    assert y >= 0 and y + ch - mascot.PAD * k <= 1920 * 0.72


def tone(path, seconds=2):
    t = np.arange(int(16000 * seconds)) / 16000
    with wave.open(str(path), "wb") as w:
        w.setnchannels(1)
        w.setsampwidth(2)
        w.setframerate(16000)
        w.writeframes((np.sin(t * 1200) * 16000).astype("<i2").tobytes())


@needs_ffmpeg
def test_track_is_transparent_and_moves(tmp_path):
    audio, out = tmp_path / "a.wav", tmp_path / "m.mkv"
    tone(audio)
    spec = {"path": str(PACK), "size_pct": 20, "side": "right", "scenes": [{"start_ms": 0, "end_ms": 2000, "mood": "", "text": ""}]}
    got = mascot.render_track(spec, str(audio), WORDS, 2, "s", ROOT, out)
    assert got["side"] == "right" and out.stat().st_size > 10000
    who = mascot.Character(PACK)
    frames = list(mascot.frames_of(who, ["A", "D"] * 20, np.ones(40), spec["scenes"], 216, "s", 0))
    cw, ch = mascot.canvas(216)
    last = np.frombuffer(frames[-1], np.uint8).reshape(ch, cw, 4)
    assert len(frames) == 40 and last[0, 0, 3] == 0 and last[..., 3].max() == 255 and frames[20] != frames[30]


def test_own_picture_needs_a_transparent_background(tmp_path):
    flat = tmp_path / "flat.png"
    cv2.imwrite(str(flat), np.zeros((20, 20, 3), np.uint8))
    with pytest.raises(ValueError, match="прозорим"):
        mascot.load_layer(flat)


def test_mascot_outside_the_allowed_folders_is_refused(tmp_path):
    outside = tmp_path / "x.png"
    outside.write_bytes(b"x")
    with pytest.raises(ValueError, match="поза"):
        mascot.render_track({"path": str(outside)}, "a.wav", [], 1, "s", ROOT, tmp_path / "o.mkv")


def test_hue_zero_keeps_colours():
    assert np.allclose(mascot.hue_matrix(0), np.eye(3), atol=1e-5)
    assert np.allclose(mascot.hue_matrix(120).sum(axis=1), 1, atol=1e-2)  # greys stay grey


def test_punch_ins_split_only_long_shots():
    scenes = [{"duration_ms": 6000}, {"duration_ms": 2000}]
    words = [{"start_ms": 2900, "end_ms": 3000, "word": "x"}]
    assert polish.punch_ins(scenes, words, 3) == [[87], []]
    assert polish.punch_ins(scenes, words, 0) == [[], []] == polish.punch_ins(scenes, words, "bad")
    assert polish.punch_zoom([]) == "" and "lt(on,60)" in polish.punch_zoom([30, 60])


def test_whoosh_is_short_and_loud_enough(tmp_path):
    with wave.open(polish.whoosh(tmp_path / "w.wav")) as w:
        pcm = np.frombuffer(w.readframes(w.getnframes()), "<i2")
        assert w.getnframes() == 24000
    assert 20000 < np.abs(pcm).max() < 32767 and abs(int(pcm[0])) < 50


def test_key_words_get_their_colour_only_on_request():
    tx = {"segments": [{"words": [{"word": w, "start_ms": i * 400, "end_ms": i * 400 + 300} for i, w in enumerate(["The", "Neon", "42"])]}]}
    plain = build_ass(tx, 0, 2)
    assert "\\1c" not in plain and "\\fscx" not in plain.split("[Events]")[1]
    ass = build_ass(tx, 0, 2, style={"color": "#FFFFFF", "key_color": "#FFB020"}, keywords=["neon"]).split("[Events]")[1]
    assert ass.count("20B0FF") == 2 and "\\t(0,110" in ass
