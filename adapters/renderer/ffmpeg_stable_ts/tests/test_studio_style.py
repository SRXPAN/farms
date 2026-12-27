"""Montage studio settings reach the subtitles, the camera and the audio mix."""
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import mixer
import multi_scene as ms
from ass_builder import build_ass

WORDS = {"segments": [{"start_ms": 0, "end_ms": 900, "text": "hello world",
                       "words": [{"word": "hello", "start_ms": 0, "end_ms": 400},
                                 {"word": "world", "start_ms": 450, "end_ms": 900}]}]}


def style_line(ass: str, name: str) -> list[str]:
    line = next(x for x in ass.splitlines() if x.startswith(f"Style: {name},"))
    return line.split(":", 1)[1].strip().split(",")


def test_without_studio_style_the_look_is_unchanged():
    default = style_line(build_ass(WORDS, 0, 2.0), "Default")
    assert default[1:4] == ["Montserrat", "68", "&H0000FFFF"] and default[16] == "4" and default[21] == "500"


def test_studio_style_sets_font_size_colour_outline_and_height():
    ass = build_ass(WORDS, 0, 2.0, style={"font": "Oswald-Bold", "size": 80, "color": "#2EC4C4",
                                          "outline": 6, "pos_pct": 30})
    default = style_line(ass, "Default")
    assert default[1:4] == ["Oswald", "80", "&H00C4C42E"]
    assert default[7] == "-1" and default[16] == "6" and default[21] == str(round(1920 * 0.30))
    assert style_line(ass, "Hook")[1] == "Oswald"
    extra = style_line(build_ass(WORDS, 0, 2.0, style={"font": "Montserrat-ExtraBold"}), "Default")
    assert extra[1] == "Montserrat ExtraBold" and extra[7] == "0"


def test_subtitles_never_enter_the_bottom_safe_zone():
    default = style_line(build_ass(WORDS, 0, 2.0, style={"pos_pct": 15, "color": "teal"}), "Default")
    assert default[21] == str(round(1920 * 0.25)) and default[3] == "&H0000FFFF"


def test_camera_motion_modes():
    assert [ms.motion_index(i, "zoom_in") for i in range(3)] == [0, 0, 0]
    assert [ms.motion_index(i, "zoom_out") for i in range(3)] == [2, 2, 2]
    assert [ms.motion_index(i, "pan") for i in range(4)] == [1, 3, 1, 3]
    assert [ms.motion_index(i, "mix") for i in range(5)] == [0, 1, 2, 3, 0]
    assert "1.08-0.08*" in ms.scene_filter(0, 30, 0.5, "zoom_out")


def test_ducking_depth_and_sfx_frequency():
    assert mixer.duck_ratio(None) == 8.0
    assert mixer.duck_ratio(-12) == 2.5 and mixer.duck_ratio(-4) == 1.25 and mixer.duck_ratio(-24) == 20.0
    cuts = [float(i) for i in range(1, 11)]
    assert mixer.sfx_cuts(cuts) == [1.0, 4.0, 7.0]
    assert mixer.sfx_cuts(cuts, 0) == [] and len(mixer.sfx_cuts(cuts, 100)) == 10
    assert mixer.sfx_cuts(cuts, 40) == [1.0, 3.0, 6.0, 8.0]
    cmd = ms.build_command([{"shot_path": "a.mp4", "duration_ms": 2000}, {"shot_path": "b.mp4", "duration_ms": 2000}],
                           "voice.wav", "music.wav", "subs.ass", "libx264", Path("out.mp4"), sfx="hit.wav",
                           ducking=True, duck_db=-12, sfx_pct=0)
    graph = cmd[cmd.index("-filter_complex") + 1]
    assert "ratio=2.5" in graph and "hit.wav" not in cmd and "[2:a]" in graph


def test_voice_loudness_target():
    assert mixer.loudnorm(None) == mixer.LOUDNORM and mixer.loudnorm(-16) == "loudnorm=I=-16:TP=-1.0:LRA=11"
    assert mixer.loudnorm(-30).startswith("loudnorm=I=-18:") and mixer.loudnorm(-13.5).startswith("loudnorm=I=-13.5:")
