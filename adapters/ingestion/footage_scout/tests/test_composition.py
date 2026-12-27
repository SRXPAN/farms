"""Foreign captions of a donor after the vertical render. No model and no network."""

import composition

CAPTION = [250, 820, 750, 900]  # burned into the lower part of the source


def test_wide_source_keeps_its_captions_above_ours():
    box = composition.visible(CAPTION, 1920, 1080, "blur_fill")
    assert box and 590 <= box[1] <= 610 and box[3] < 650
    got = composition.judge([[CAPTION], [CAPTION], [CAPTION]], 1920, 1080, "blur_fill", (680, 760))
    assert got == {"frames": 3, "text": 3, "clash": False, "label": "captions"}


def test_vertical_source_puts_them_under_ours():
    low = [250, 690, 750, 740]
    assert composition.judge([[low], [], [low]], 1080, 1920, "blur_fill", (680, 760))["clash"]
    assert not composition.judge([[low], [], []], 1080, 1920, "blur_fill", (680, 760))["clash"]  # one passing sign


def test_place_from_the_renderer_is_used():
    got = composition.visible(CAPTION, 1920, 1080, [0, 542, 1080, 608])
    assert got == [250, round((542 + 0.82 * 608) / 1.92), 750, round((542 + 0.9 * 608) / 1.92)]
    assert composition.visible([0, 100, 200, 150], 640, 360, [-1166, 0, 3413, 1920]) is None


def test_cropped_text_is_not_visible():
    assert composition.visible([0, 100, 200, 150], 1920, 1080, "center_crop") is None
    assert composition.judge([[], [], []], 1080, 1920, "blur_fill", (680, 760))["label"] == "clear"
