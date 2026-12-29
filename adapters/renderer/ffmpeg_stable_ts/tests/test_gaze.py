"""The host in the corner leaves the main thing of a shot free: it changes the side, then the size, then goes away."""

import sys
from pathlib import Path

import cv2
import numpy as np
import pytest

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import gaze
import layout
import stage

ROOT = Path(__file__).resolve().parents[4]
PLACE = {"size_pct": 38, "words": layout.subtitle_top(28, 68), "hook": False}


def shot(folder: Path, *things: tuple[int, int, int], size: tuple[int, int] = (1080, 1920), even: bool = False) -> dict:
    """A quiet ground with bright round things on it: x, y and radius."""
    w, h = size
    noise = np.random.default_rng(7).integers(-6, 7, (h, w, 1))
    img = np.clip(np.full((h, w, 3), (120, 110, 100)) + (0 if even else noise), 0, 255).astype(np.uint8)
    for x, y, r in things:
        cv2.circle(img, (x, y), r, (30, 60, 220), -1)
        cv2.circle(img, (x, y), r // 2, (240, 240, 240), max(2, r // 12))
    path = folder / "shot.avi"
    out = cv2.VideoWriter(str(path), cv2.VideoWriter_fourcc(*"MJPG"), 30, (w, h))
    for _ in range(20):
        out.write(img)
    out.release()
    return {"shot_path": str(path), "frames": 20}


def choose(s: dict, sides: list[str], spec: dict | None = None, framing: dict | None = None):
    at = stage.Span(1, "corner", [0], 0, 20, spec or {})
    return stage._choose(at, sides, PLACE, [(s, framing or {"mode": "crop", "path": [0.5]})], ROOT)


@pytest.mark.parametrize(("x", "side"), [(280, "right"), (690, "left")])
def test_the_host_stands_beside_the_thing(tmp_path, x, side):
    for usual in (["left", "right"], ["right", "left"]):
        found, got, problem, share = choose(shot(tmp_path, (x, 980, 190)), usual)
        assert (got, problem) == (side, "") and share < 0.1
        assert found[0].width == layout.spots("corner", side, **PLACE)[0].width, "there was room for the usual size"


def test_the_side_of_the_brand_stays_when_nothing_is_hidden(tmp_path):
    high = shot(tmp_path, (560, 400, 200))
    assert [choose(high, s)[1] for s in (["left", "right"], ["right", "left"])] == ["left", "right"]


def test_a_thing_in_the_middle_makes_the_host_smaller(tmp_path):
    usual = layout.spots("corner", "left", **PLACE)[0]
    middle = shot(tmp_path, (560, 720, 260))
    assert gaze.hidden(gaze.map_of(middle, {"mode": "crop", "path": [0.5]}), usual.box()) > stage.MAIN
    found, _, problem, share = choose(middle, ["left", "right"])
    assert not problem and found[0].width < usual.width and share <= stage.MAIN
    kept = choose(middle, ["left", "right"], {"size_pct": 38})  # the size the author gave to the scene is not changed
    assert kept[0][0].width == usual.width and "головний предмет" in kept[2]


def test_the_greeting_does_not_cover_the_thing(tmp_path):
    s, at = shot(tmp_path, (640, 820, 230)), stage.Span(1, "corner", [0], 0, 20, {})
    path = {"mode": "crop", "path": [0.5]}
    large = layout.spots("corner", "left", **PLACE, greet=True)[0]
    assert gaze.hidden(gaze.map_of(s, path), large.box()) > stage.MAIN
    found, _, problem, share = stage._choose(at, ["left", "right"], PLACE | {"greet": True}, [(s, path)], ROOT)
    assert not problem and share <= stage.MAIN and found[0].grow == 1
    empty = shot(tmp_path, (560, 330, 150))  # with a free place the host still greets the viewer
    assert stage._choose(at, ["left", "right"], PLACE | {"greet": True}, [(empty, path)], ROOT)[0][0].grow > 1


def test_the_author_is_told_about_a_hidden_thing(tmp_path):
    found, side, problem, share = choose(shot(tmp_path, (240, 1000, 170)), ["left"])
    assert found and side == "left" and "головний предмет" in problem and share > 0.5


def test_the_map_follows_the_crop(tmp_path):
    wide = shot(tmp_path, (1500, 500, 180), size=(1920, 1080))
    for path, low, high in (([0.5], 0, 0.3), ([0.78], 0.3, 0.7)):
        eye = gaze.map_of(wide, {"mode": "crop", "path": path})
        if path == [0.78]:
            place = float((eye.sum(axis=0) * np.arange(eye.shape[1])).sum()) / eye.shape[1]
            assert low < place < high
        else:
            assert gaze.hidden(eye, (0, 0, 1080, 1920)) == pytest.approx(1 if eye is not None else 0, abs=1e-3)


def test_an_even_picture_has_no_main_thing(tmp_path):
    flat = shot(tmp_path, even=True)
    assert gaze.map_of(flat, {"mode": "crop", "path": [0.5]}) is None
    assert choose(flat, ["right", "left"])[1:] == ("right", "", 0.0)
