"""The smart camera follows a moving subject inside a shot (OSS #4) with real FFmpeg and OpenCV."""
import shutil
import subprocess
import sys
from pathlib import Path

import pytest

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import multi_scene as ms
import smart_crop

FFMPEG = shutil.which("ffmpeg") or str(Path(__file__).resolve().parents[4] / "tools" / "ffmpeg" / "ffmpeg.exe")
pytestmark = pytest.mark.skipif(not Path(FFMPEG).exists() and not shutil.which("ffmpeg"), reason="ffmpeg required")


def run(*args: str) -> bytes:
    return subprocess.run([FFMPEG, "-hide_banner", "-loglevel", "error", *args], check=True, capture_output=True).stdout


def test_focus_expression_shapes():
    assert ms.focus_expr(0.42, 90) == "0.420"
    assert ms.focus_expr([0.5], 90) == "0.500"
    expr = ms.focus_expr([0.2, 0.5, 0.8], 90)
    assert expr.startswith("if(lt((n/89),0.15),0.200,") and expr.count("if(") == 3


def test_crop_follows_subject_across_the_frame(tmp_path):
    shot = tmp_path / "shot.mp4"
    run("-f", "lavfi", "-i", "color=c=0x123456:s=640x360:d=3:r=30[bg];"
        "color=c=0xffbb33:s=70x70:d=3:r=30,drawbox=x=0:y=0:w=iw:h=ih:c=white:t=5[box];"
        "[bg][box]overlay=x='40+460*t/3':y=145", "-pix_fmt", "yuv420p", str(shot))
    path = smart_crop.detect_focus_path(shot, used_frames=90)
    assert len(path) == 3 and path[0] < 0.3 and path[2] > 0.7, path

    graph = ms.scene_filter(0, 90, path, motion="zoom_in").replace("[0:v]", "").replace("[v0]", "")
    raw = run("-i", str(shot), "-vf", graph + ",crop=1080:2:0:955,format=rgb24", "-f", "rawvideo", "-")
    row = 1080 * 2 * 3
    frames = len(raw) // row
    assert frames >= 88
    lost = [f for f in range(frames)
            if not any(min(raw[f * row + i:f * row + i + 3]) > 200 for i in range(0, 1080 * 3, 3))]
    assert not lost, f"subject left the crop in frames {lost[:5]}"

    fixed = ms.scene_filter(0, 90, 0.5, motion="zoom_in").replace("[0:v]", "").replace("[v0]", "")
    still = run("-i", str(shot), "-vf", fixed + ",crop=1080:2:0:955,format=rgb24", "-f", "rawvideo", "-")
    missing = sum(not any(min(still[f * row + i:f * row + i + 3]) > 200 for i in range(0, 1080 * 3, 3))
                  for f in range(len(still) // row))
    assert missing > 10, "a fixed centre crop must lose this subject, otherwise the test proves nothing"
