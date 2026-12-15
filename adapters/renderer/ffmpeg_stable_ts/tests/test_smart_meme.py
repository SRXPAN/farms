"""Offline unit tests for CPU smart 9:16 crop and green-screen meme colorkey overlay."""

from __future__ import annotations

import subprocess
import sys
from pathlib import Path
from unittest.mock import Mock

import cv2
import numpy as np

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))

import multi_scene
import smart_crop


def test_smart_crop_releases_unopened_windows_capture(monkeypatch, tmp_path: Path):
    capture = Mock()
    capture.isOpened.return_value = False
    monkeypatch.setattr(cv2, "VideoCapture", lambda path: capture)
    assert smart_crop.detect_focus_x(tmp_path / "offline.mp4") == 0.5
    capture.release.assert_called_once_with()


def test_smart_crop_handles_decoder_init_failure(monkeypatch, tmp_path: Path):
    monkeypatch.setattr(cv2, "VideoCapture", Mock(side_effect=cv2.error("decoder unavailable")))
    assert smart_crop.detect_focus_x(tmp_path / "broken.mp4") == 0.5


def test_faint_grid_does_not_pull_subject_out_of_crop(monkeypatch, tmp_path: Path):
    capture = Mock()
    capture.get.return_value = 1
    monkeypatch.setattr(cv2, "VideoCapture", lambda path: capture)
    monkeypatch.setattr(smart_crop, "_face_cascade", lambda: None)
    for x in (72, 248):
        frame = np.full((180, 320, 3), 50, dtype=np.uint8)
        frame[::20, :] = frame[:, ::20] = 60
        cv2.rectangle(frame, (x - 17, 72), (x + 17, 106), (255, 255, 255), 3)
        capture.read.return_value = (True, frame)
        focus = smart_crop.detect_focus_x(tmp_path / "grid.mp4")
        assert abs(focus * 320 - x) <= 6


def test_overlay_has_bounded_height_and_waits_for_hook(tmp_path: Path):
    cmd = multi_scene.build_command(
        [{"shot_path": "clip.mp4", "duration_ms": 8000}],
        "voice.wav", None, "subs.ass", "libx264", tmp_path / "out.mp4", meme="tall.mp4", has_hook=True,
    )
    graph = cmd[cmd.index("-filter_complex") + 1]
    assert "setpts=PTS-STARTPTS+3.60/TB" in graph
    assert "scale=360:240:force_original_aspect_ratio=decrease" in graph
    assert "overlay=x=W-w-170:y=520" in graph
    assert graph.index("overlay=") < graph.index("ass=filename=")


def test_smart_crop_tracks_off_center_subject(tmp_path: Path):
    vid = tmp_path / "off_center.mp4"
    writer = cv2.VideoWriter(str(vid), cv2.VideoWriter_fourcc(*"mp4v"), 10.0, (320, 180))
    frame = np.zeros((180, 320, 3), dtype=np.uint8)
    # Place high-contrast checkerboard subject strictly on the right side (x in 240..300)
    for y in range(40, 140, 8):
        for x in range(240, 304, 8):
            if ((x // 8) + (y // 8)) % 2 == 0:
                frame[y : y + 8, x : x + 8] = (255, 255, 255)
    for _ in range(10):
        writer.write(frame)
    writer.release()

    fx = smart_crop.detect_focus_x(vid)
    assert fx > 0.60, f"expected smart_crop to shift right (>0.60), got {fx}"


def test_multi_scene_green_screen_meme_colorkey_renders(tmp_path: Path):
    shot = tmp_path / "shot.mp4"
    meme = tmp_path / "meme.mp4"
    audio = tmp_path / "voice.wav"
    ass = tmp_path / "subs.ass"
    out = tmp_path / "out.mp4"

    # Generate 3.5s blue test shot, 1.5s green-screen meme with red box, and 3.5s tone audio.
    subprocess.run(
        ["ffmpeg", "-y", "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "color=c=blue:s=640x360:d=3.5:r=30", "-c:v", "libx264", "-pix_fmt", "yuv420p", str(shot)],
        check=True,
    )
    subprocess.run(
        ["ffmpeg", "-y", "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "color=c=0x00ff00:s=320x240:d=1.5:r=30", "-vf", "drawbox=x=80:y=60:w=160:h=120:color=red:t=fill", "-c:v", "libx264", "-pix_fmt", "yuv420p", str(meme)],
        check=True,
    )
    subprocess.run(
        ["ffmpeg", "-y", "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "sine=frequency=440:duration=3.5", "-ar", "48000", str(audio)],
        check=True,
    )
    ass.write_text("[Script Info]\nScriptType: v4.00+\nPlayResX: 1080\nPlayResY: 1920\n[V4+ Styles]\nFormat: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\nStyle: Default,Arial,60,&H00FFFFFF,&H0000FFFF,&H00000000,&H80000000,-1,0,0,0,100,100,0,0,1,4,0,2,40,40,360,1\n[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\nDialogue: 0,0:00:00.10,0:00:03.00,Default,,0,0,0,,Test meme\n", encoding="utf-8")

    scenes = [{"shot_path": str(shot), "duration_ms": 3500, "frames": 105}]
    cmd = multi_scene.build_command(scenes, str(audio), None, ass.name, "libx264", out, sfx=None, meme=str(meme), focus_xs=[0.65])
    assert any("colorkey=0x00ff00" in arg for arg in cmd)
    proc = subprocess.run(cmd, cwd=str(tmp_path), capture_output=True, text=True, check=False)
    assert proc.returncode == 0, proc.stderr
    assert out.is_file() and out.stat().st_size > 1000
