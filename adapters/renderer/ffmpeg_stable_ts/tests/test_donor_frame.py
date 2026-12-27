"""Where a donor clip stands in the vertical frame. Drawn sources, no network."""

import subprocess
import sys
from pathlib import Path

import cv2
import numpy as np
import pytest

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))

import donor_frame as df

ROOT = Path(__file__).resolve().parents[4]
RNG = np.random.default_rng(3)
BUSY = cv2.resize(RNG.integers(0, 255, (180, 320, 3), np.uint8), (640, 360), interpolation=cv2.INTER_NEAREST)


def _clip(path, frames, fps=10):
    h, w = frames[0].shape[:2]
    out = cv2.VideoWriter(str(path), cv2.VideoWriter_fourcc(*"mp4v"), fps, (w, h))
    for f in frames:
        out.write(f)
    out.release()
    return path


def _still(path, img, count=30):
    return _clip(path, [img] * count)


def _plan(path, style=None):
    return df.plan(path, 0, 3, style, ROOT)


def test_wide_picture_is_shown_whole_on_a_drawn_background(tmp_path):
    got = _plan(_still(tmp_path / "a.mp4", BUSY))
    assert got["layout"] == "panel" and got["used"] == [0, 0, 1000, 1000] and got["useful_pct"] == 32
    x, y, w, h = got["placed"]
    assert (x, w) == (0, 1080) and abs(h - 608) <= 1 and 470 <= y and y + h <= 1251  # between the hook and the captions


def test_vertical_picture_between_black_bars_fills_the_screen(tmp_path):
    img = np.zeros((360, 640, 3), np.uint8)
    img[:, 219:421] = BUSY[:, 219:421]
    got = _plan(_still(tmp_path / "a.mp4", img))
    assert got["layout"] == "whole" and got["useful_pct"] >= 97 and 335 <= got["used"][0] <= 350 and 650 <= got["used"][2] <= 665


def test_empty_sides_may_go_and_a_mark_in_the_corner_may_not(tmp_path):
    img = np.full((360, 640, 3), 90, np.uint8)
    img[40:330, 240:400] = BUSY[40:330, 240:400]
    got = _plan(_still(tmp_path / "a.mp4", img))
    assert got["layout"] == "crop" and got["useful_pct"] == 100 and got["used"][0] <= 375 and got["used"][2] >= 625
    cv2.putText(img, "@author", (520, 340), cv2.FONT_HERSHEY_SIMPLEX, 0.7, (255, 255, 255), 2)
    assert _plan(_still(tmp_path / "b.mp4", img))["layout"] == "panel"


def test_dark_film_is_not_taken_for_bars(tmp_path):
    img = np.full((360, 640, 3), 8, np.uint8)
    img[170:190, 300:330] = 200
    assert _plan(_still(tmp_path / "a.mp4", img))["used"] == [0, 0, 1000, 1000]


def test_small_steady_face_in_a_corner_is_another_camera():
    face, big = (0.05, 0.7, 0.08, 0.14), (0.05, 0.1, 0.3, 0.5)
    assert df.small_window([[face]] * 6)
    assert not df.small_window([[face], [], [], [], [], []]) and not df.small_window([[big]] * 6)
    walks = [[(0.02 + k * 0.05, 0.7, 0.08, 0.14)] for k in range(6)]
    assert not df.small_window(walks)


def test_unreadable_source_is_said(tmp_path):
    (tmp_path / "a.mp4").write_bytes(b"no")
    with pytest.raises(ValueError):
        _plan(tmp_path / "a.mp4")


@pytest.mark.parametrize("kind", ["panel", "crop", "whole"])
def test_graph_keeps_the_proportions(tmp_path, kind):
    """A circle of the source stays a circle on the screen, exactly where the plan says."""
    img = np.full((360, 640, 3), 90, np.uint8)
    if kind == "panel":
        img[::12, :] = 0
    if kind == "whole":
        img[:, :219] = img[:, 421:] = 0
    cv2.circle(img, (320, 180), 60, (0, 0, 255), -1)
    frame = _plan(_still(tmp_path / "a.mp4", img))
    assert frame["layout"] == kind
    more = ["-i", str(df.background(tmp_path, frame))] if kind == "panel" else []
    subprocess.run(["ffmpeg", "-y", "-v", "error", "-i", str(tmp_path / "a.mp4"), *more, "-filter_complex", df.graph(frame) + "[v]",
                    "-map", "[v]", "-frames:v", "1", str(tmp_path / "o.png")], check=True, timeout=60)
    out = cv2.imread(str(tmp_path / "o.png")).astype(int)
    assert out.shape == (1920, 1080, 3)
    ys, xs = np.nonzero((out[..., 2] > 150) & (out[..., 0] < 80))
    wide, high = xs.max() - xs.min(), ys.max() - ys.min()
    x, y, w, h = frame["placed"]
    assert abs(wide - high) <= 8 and abs((xs.max() + xs.min()) / 2 - (x + w / 2)) <= 8 and abs((ys.max() + ys.min()) / 2 - (y + h / 2)) <= 8
