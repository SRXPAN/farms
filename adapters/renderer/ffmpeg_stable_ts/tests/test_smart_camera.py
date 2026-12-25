"""Smart camera tests (OSS #4): tracking, active-speaker switch, 2-face blur_fill, cut reset, static stability."""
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


def _two_face_boxes(cx_left: float, cx_right: float, w: float = 0.16, h: float = 0.36):
    y = 0.28
    left = (cx_left - w / 2.0, y, w, h, cx_left, w, w * h, 0.95)
    right = (cx_right - w / 2.0, y, w, h, cx_right, w, w * h, 0.95)
    return [left, right]


def test_focus_expression_shapes():
    assert ms.focus_expr(0.42, 90) == "0.420"
    assert ms.focus_expr([0.5], 90) == "0.500"
    expr3 = ms.focus_expr([0.2, 0.5, 0.8], 90)
    assert expr3.startswith("if(lt((n/89),0.15),0.200,") and expr3.count("if(") == 3
    expr5 = ms.focus_expr([0.2, 0.35, 0.5, 0.65, 0.8], 90)
    assert expr5.startswith("if(lt((n/89),0.1),0.200,") and expr5.count("if(") == 5


def test_detect_faces_with_scores_shape():
    import numpy as np

    class _FakeFaceDet:
        @staticmethod
        def create(*_args, **_kwargs):
            return _FakeFaceDet()

        def detect(self, _frame):
            return 1, np.array([[64.0, 36.0, 64.0, 72.0, 0.0, 0.0, 0.91]], dtype=np.float32)

    class _FakeCV2:
        FaceDetectorYN = _FakeFaceDet

    frame = np.zeros((180, 320, 3), dtype=np.uint8)
    faces = smart_crop.detect_faces_with_scores(_FakeCV2, frame, Path("dummy.onnx"))
    assert len(faces) == 1
    cx, w, area, score = faces[0]
    assert abs(cx - 0.3) < 1e-3 and abs(w - 0.2) < 1e-3
    assert abs(area - 0.08) < 1e-3 and abs(score - 0.91) < 1e-3


def test_crop_follows_subject_across_the_frame(tmp_path):
    shot = tmp_path / "shot.mp4"
    run("-f", "lavfi", "-i", "color=c=0x123456:s=640x360:d=3:r=30[bg];"
        "color=c=0xffbb33:s=70x70:d=3:r=30,drawbox=x=0:y=0:w=iw:h=ih:c=white:t=5[box];"
        "[bg][box]overlay=x='40+460*t/3':y=145", "-pix_fmt", "yuv420p", str(shot))
    path = smart_crop.detect_focus_path(shot, used_frames=90)
    assert len(path) == 5 and path[0] < 0.3 and path[-1] > 0.7, path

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


def test_two_person_active_speaker_switch(tmp_path, monkeypatch):
    # Samples at 0.3s, 0.9s, 1.5s, 2.1s, 2.7s: left mouth opens/closes in first half, right in second half.
    shot = tmp_path / "interview_switch.mp4"
    run("-f", "lavfi", "-i", "color=c=0x181820:s=640x360:d=3:r=30[bg];"
        "color=c=0xffffff:s=48x40:d=3:r=30[m1];"
        "color=c=0xffffff:s=48x40:d=3:r=30[m2];"
        "[bg][m1]overlay=x=116:y=185:enable='between(t,0.50,1.10)'[t1];"
        "[t1][m2]overlay=x=476:y=185:enable='between(t,1.80,2.40)'",
        "-pix_fmt", "yuv420p", str(shot))
    boxes = _two_face_boxes(0.22, 0.78)
    monkeypatch.setattr(smart_crop, "_detect_face_boxes", lambda *_args, **_kwargs: boxes)

    fr = smart_crop.detect_framing(shot, used_frames=90)
    assert fr["mode"] == "crop", fr
    assert fr["two_face_ambiguous"] is False
    assert len(fr["path"]) == 5 and fr["path"][0] < 0.35 and fr["path"][-1] > 0.65, fr


def test_wide_two_person_ambiguity_uses_blur_fill_without_clipping(tmp_path, monkeypatch):
    shot = tmp_path / "wide_two.mp4"
    # Two bright face markers at far left (x=0.20) and far right (x=0.80), static -> ambiguous.
    run("-f", "lavfi", "-i", "color=c=0x101018:s=640x360:d=2:r=30[bg];"
        "color=c=0xff4040:s=64x64:d=2:r=30[fl];"
        "color=c=0x40ff60:s=64x64:d=2:r=30[fr];"
        "[bg][fl]overlay=x=96:y=148[t1];"
        "[t1][fr]overlay=x=480:y=148", "-pix_fmt", "yuv420p", str(shot))
    boxes = _two_face_boxes(0.20, 0.80, w=0.14)
    monkeypatch.setattr(smart_crop, "_detect_face_boxes", lambda *_args, **_kwargs: boxes)

    fr = smart_crop.detect_framing(shot, used_frames=60)
    assert fr["mode"] == "blur_fill", fr
    assert fr["two_face_ambiguous"] is True

    graph = ms.scene_filter(0, 60, fr["path"], mode=fr["mode"]).replace("[0:v]", "").replace("[v0]", "")
    # Extract the center horizontal band of the first frame to confirm 1080x1920 and both markers intact.
    raw = run("-i", str(shot), "-filter_complex",
              f"[0:v]{graph}[out];[out]trim=end_frame=1,format=rgb24,crop=1080:1:0:960",
              "-f", "rawvideo", "-")
    assert len(raw) == 1080 * 3
    pixels = [(raw[i], raw[i + 1], raw[i + 2]) for i in range(0, len(raw), 3)]
    has_left_red = any(r > 180 and g < 110 and b < 110 for r, g, b in pixels[:540])
    has_right_green = any(g > 180 and r < 110 and b < 130 for r, g, b in pixels[540:])
    assert has_left_red and has_right_green, "blur_fill must keep both wide faces unclipped"


def test_narrow_two_person_fits_inside_crop_midpoint(tmp_path, monkeypatch):
    shot = tmp_path / "narrow_two.mp4"
    run("-f", "lavfi", "-i", "color=c=0x101018:s=640x360:d=2:r=30", "-pix_fmt", "yuv420p", str(shot))
    boxes = _two_face_boxes(0.45, 0.55, w=0.08)
    monkeypatch.setattr(smart_crop, "_detect_face_boxes", lambda *_args, **_kwargs: boxes)

    fr = smart_crop.detect_framing(shot, used_frames=60)
    assert fr["mode"] == "crop" and fr["two_face_ambiguous"] is False, fr
    assert len(fr["path"]) == 1 and 0.45 <= fr["path"][0] <= 0.55, fr


def test_cut_resets_framing_independently_across_shots(tmp_path):
    shot_a = tmp_path / "shot_a.mp4"
    shot_b = tmp_path / "shot_b.mp4"
    run("-f", "lavfi", "-i", "color=c=0x101018:s=640x360:d=2:r=30[bg];"
        "color=c=0xffcc33:s=70x70:d=2:r=30,drawbox=x=0:y=0:w=iw:h=ih:c=white:t=5[box];"
        "[bg][box]overlay=x=70:y=145", "-pix_fmt", "yuv420p", str(shot_a))
    run("-f", "lavfi", "-i", "color=c=0x101018:s=640x360:d=2:r=30[bg];"
        "color=c=0x33ccff:s=70x70:d=2:r=30,drawbox=x=0:y=0:w=iw:h=ih:c=white:t=5[box];"
        "[bg][box]overlay=x=500:y=145", "-pix_fmt", "yuv420p", str(shot_b))

    fr_a = smart_crop.detect_framing(shot_a, used_frames=60)
    fr_b = smart_crop.detect_framing(shot_b, used_frames=60)
    assert fr_a["path"][0] < 0.30 and fr_b["path"][0] > 0.70, (fr_a, fr_b)

    cmd = ms.build_command(
        [{"shot_path": str(shot_a), "duration_ms": 1000, "frames": 30},
         {"shot_path": str(shot_b), "duration_ms": 1000, "frames": 30}],
        "voice.wav", None, "subs.ass", "libx264", tmp_path / "out.mp4",
        framings=[{"mode": "blur_fill", "path": [0.5], "two_face_ambiguous": True}, fr_b],
    )
    fc = cmd[cmd.index("-filter_complex") + 1]
    assert "boxblur=20:5" in fc and "[bg0]" in fc and "[fg0]" in fc and "crop=w=" in fc


def test_static_gameplay_shot_has_no_jitter(tmp_path):
    shot = tmp_path / "gameplay.mp4"
    run("-f", "lavfi", "-i", "color=c=0x182230:s=640x360:d=3:r=30[bg];"
        "color=c=0x00ffaa:s=90x90:d=3:r=30,drawbox=x=0:y=0:w=iw:h=ih:c=white:t=4[hud];"
        "[bg][hud]overlay=x=420:y=130", "-pix_fmt", "yuv420p", str(shot))
    fr = smart_crop.detect_framing(shot, used_frames=90)
    assert fr["mode"] == "crop" and fr["two_face_ambiguous"] is False
    assert len(fr["path"]) == 1, f"static gameplay should collapse to a single value, got {fr['path']}"
