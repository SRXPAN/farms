"""Offline CPU unit tests for YuNet smart_crop, rembg u2netp overlays, cover stickers, and FFmpeg graph."""

from __future__ import annotations

import hashlib
import io
import os
import shutil
import subprocess
import sys
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import Mock

import cv2
import numpy as np
import pytest
from PIL import Image

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))

import multi_scene
import overlays
import smart_crop


def _fake_capture(frame: np.ndarray) -> Mock:
    cap = Mock()
    cap.isOpened.return_value = True
    cap.get.return_value = 1
    cap.read.return_value = (True, frame)
    return cap


def test_smart_crop_yunet_prioritized_over_haar_and_sobel(monkeypatch, tmp_path: Path):
    model = tmp_path / "tools" / "models" / "opencv" / "face_detection_yunet_2023mar.onnx"
    model.parent.mkdir(parents=True)
    model.write_bytes(b"fake-onnx")

    frame = np.zeros((180, 320, 3), dtype=np.uint8)
    monkeypatch.setattr(cv2, "VideoCapture", lambda _p: _fake_capture(frame))
    monkeypatch.setattr(smart_crop, "_face_cascade", lambda: (_ for _ in ()).throw(AssertionError("Haar called")))

    fake_det = Mock()
    # [x, y, w, h, ..., score]: smaller left face vs larger higher-confidence right face
    fake_det.detect.return_value = (
        1,
        np.array(
            [
                [20.0, 40.0, 20.0, 20.0, 0.70],
                [230.0, 30.0, 40.0, 50.0, 0.95],
            ],
            dtype=np.float32,
        ),
    )
    monkeypatch.setattr(cv2.FaceDetectorYN, "create", lambda *a, **kw: fake_det)

    fx = smart_crop.detect_focus_x(tmp_path / "shot.mp4", project_root=tmp_path)
    assert fx == round((230.0 + 20.0) / 320.0, 3)


def test_smart_crop_sobel_and_center_fallbacks(monkeypatch, tmp_path: Path):
    blank = np.full((180, 320, 3), 128, dtype=np.uint8)
    monkeypatch.setattr(cv2, "VideoCapture", lambda _p: _fake_capture(blank))
    monkeypatch.setattr(smart_crop, "_face_cascade", lambda: None)
    assert smart_crop.detect_focus_x(tmp_path / "blank.mp4", project_root=tmp_path) == 0.5

    edge_frame = np.zeros((180, 320, 3), dtype=np.uint8)
    cv2.rectangle(edge_frame, (40, 40), (80, 140), (255, 255, 255), 4)
    monkeypatch.setattr(cv2, "VideoCapture", lambda _p: _fake_capture(edge_frame))
    fx = smart_crop.detect_focus_x(tmp_path / "edge.mp4", project_root=tmp_path)
    assert 0.15 <= fx < 0.35


def test_smart_crop_real_yunet_model_if_present(tmp_path: Path):
    repo_root = Path(__file__).resolve().parents[4]
    real_yunet = repo_root / "tools" / "models" / "opencv" / "face_detection_yunet_2023mar.onnx"
    if not real_yunet.is_file():
        pytest.skip("YuNet ONNX model not downloaded")
    vid = tmp_path / "blank.mp4"
    writer = cv2.VideoWriter(str(vid), cv2.VideoWriter_fourcc(*"mp4v"), 10.0, (320, 180))
    for _ in range(3):
        writer.write(np.full((180, 320, 3), 120, dtype=np.uint8))
    writer.release()
    assert smart_crop.detect_focus_x(vid, yunet_path=real_yunet) == 0.5


def test_prepare_overlay_skips_when_missing_or_offline_weights_absent(tmp_path: Path):
    assert overlays.prepare_overlay(None, tmp_path) is None
    assert overlays.prepare_overlay(tmp_path / "missing.png", tmp_path) is None

    img = tmp_path / "input.png"
    Image.new("RGB", (64, 64), (200, 40, 40)).save(img)
    assert overlays.prepare_overlay(img, tmp_path) is None


def test_prepare_overlay_mock_session_and_sha256_cache(monkeypatch, tmp_path: Path):
    img = tmp_path / "item.png"
    Image.new("RGB", (64, 64), (20, 180, 220)).save(img)
    expected_sha = hashlib.sha256(img.read_bytes()).hexdigest()

    buf = io.BytesIO()
    Image.new("RGBA", (64, 64), (20, 180, 220, 255)).save(buf, format="PNG")
    fake_png = buf.getvalue()

    calls = 0

    def factory():
        nonlocal calls
        calls += 1
        return SimpleNamespace(name="mock-session")

    import rembg

    monkeypatch.setattr(rembg, "remove", lambda _raw, session=None: fake_png)

    out1 = overlays.prepare_overlay(img, tmp_path, session_factory=factory)
    assert out1 == tmp_path / "data" / "cache" / "overlays" / f"{expected_sha}.png"
    assert out1.is_file() and calls == 1
    assert os.environ["U2NET_HOME"] == str((tmp_path / "tools" / "models" / "u2net").resolve())

    # Second call with same bytes hits cache without invoking session_factory again.
    out2 = overlays.prepare_overlay(img, tmp_path, session_factory=factory)
    assert out2 == out1 and calls == 1


def test_an_installed_copy_without_rembg_goes_on_without_a_sticker(monkeypatch, tmp_path: Path):
    img = tmp_path / "item.png"
    Image.new("RGB", (64, 64), (20, 180, 220)).save(img)
    monkeypatch.setitem(sys.modules, "rembg", None)  # import raises ImportError
    assert overlays.prepare_overlay(img, tmp_path, session_factory=lambda: None) is None
    assert not list(tmp_path.rglob("*.part.png"))


def test_prepare_overlay_real_u2netp_if_present(tmp_path: Path):
    repo_root = Path(__file__).resolve().parents[4]
    real_weights = repo_root / "tools" / "models" / "u2net" / "u2netp.onnx"
    if not real_weights.is_file():
        pytest.skip("u2netp.onnx weights not downloaded")

    u2dir = tmp_path / "tools" / "models" / "u2net"
    u2dir.mkdir(parents=True)
    shutil.copyfile(real_weights, u2dir / "u2netp.onnx")

    arr = np.zeros((128, 128, 3), dtype=np.uint8)
    cv2.circle(arr, (64, 64), 38, (240, 240, 240), -1)
    src = tmp_path / "circle.png"
    Image.fromarray(arr).save(src)

    out = overlays.prepare_overlay(src, tmp_path)
    assert out is not None and out.is_file()
    with Image.open(out) as cutout:
        assert cutout.mode == "RGBA"
        alpha = cutout.getchannel("A")
        lo, hi = alpha.getextrema()
        assert lo < 128 and hi > 128


def test_apply_cover_sticker(tmp_path: Path):
    cover = tmp_path / "cover.jpg"
    sticker = tmp_path / "sticker.png"
    assert overlays.apply_cover_sticker(cover, sticker) is False

    Image.new("RGB", (1080, 1920), (0, 0, 0)).save(cover, format="JPEG")
    assert overlays.apply_cover_sticker(cover, None) is False

    Image.new("RGBA", (500, 500), (255, 20, 20, 255)).save(sticker, format="PNG")
    assert overlays.apply_cover_sticker(cover, sticker) is True

    with Image.open(cover) as result:
        assert result.size == (1080, 1920)
        # Top-left remains dark; bottom-right above safe zone has bright red sticker.
        assert result.getpixel((40, 40))[0] < 20
        r, g, b = result.getpixel((1080 - 118 - 100, 1920 - 537 - 100))
        assert r > 180 and g < 60 and b < 60


def test_build_command_with_overlay_non_overlapping_and_before_subtitles(tmp_path: Path):
    ov = tmp_path / "sticker.png"
    cmd = multi_scene.build_command(
        [{"shot_path": "clip.mp4", "duration_ms": 8000}],
        "voice.wav", None, "subs.ass", "libx264", tmp_path / "out.mp4",
        meme="meme.mp4", has_hook=True, overlay=ov,
    )
    assert "-loop" in cmd and "2.2" in cmd and str(ov) in cmd
    graph = cmd[cmd.index("-filter_complex") + 1]
    assert "scale=280:280:force_original_aspect_ratio=decrease:force_divisible_by=2" in graph
    assert "overlay=x=W-w-120:y=H-h-560:eof_action=pass:shortest=0[vov]" in graph
    # start_at = 3.60 -> ov_start >= 6.20, strictly after meme window (3.60..6.10).
    assert "setpts=PTS-STARTPTS+6.20/TB[ov]" in graph
    assert graph.index("[vov]") < graph.index("ass=filename=")

    short_cmd = multi_scene.build_command(
        [{"shot_path": "clip.mp4", "duration_ms": 3500}],
        "voice.wav", None, "subs.ass", "libx264", tmp_path / "short.mp4", overlay=ov,
    )
    assert str(ov) not in short_cmd


@pytest.mark.skipif(not shutil.which("ffmpeg"), reason="ffmpeg required")
def test_multi_scene_overlay_png_renders_with_odd_dimensions(tmp_path: Path):
    shot = tmp_path / "shot.mp4"
    audio = tmp_path / "voice.wav"
    ass = tmp_path / "subs.ass"
    ov = tmp_path / "sticker.png"
    out = tmp_path / "out.mp4"

    subprocess.run(
        ["ffmpeg", "-y", "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i",
         "color=c=navy:s=640x360:d=4.5:r=30", "-c:v", "libx264", "-pix_fmt", "yuv420p", str(shot)],
        check=True,
    )
    subprocess.run(
        ["ffmpeg", "-y", "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i",
         "sine=frequency=440:duration=4.5", "-ar", "48000", str(audio)],
        check=True,
    )
    Image.new("RGBA", (131, 97), (255, 160, 0, 220)).save(ov, format="PNG")
    ass.write_text(multi_scene.build_ass({"segments": []}, 0, 4.5), encoding="utf-8")

    scenes = [{"shot_path": str(shot), "duration_ms": 4500, "frames": 135}]
    cmd = multi_scene.build_command(scenes, str(audio), None, ass.name, "libx264", out, overlay=ov)
    proc = subprocess.run(cmd, cwd=str(tmp_path), capture_output=True, text=True, check=False)
    assert proc.returncode == 0, proc.stderr
    assert out.is_file() and out.stat().st_size > 1000
