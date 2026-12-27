from __future__ import annotations

import json
from pathlib import Path

import pytest

import evaluate


def test_calibration_and_control_never_share_a_source() -> None:
    pairs = [{"source": s, "fits": f, "score": v} for s, f, v in
             [("a", True, 0.30), ("a", False, 0.20), ("a", False, 0.24), ("b", True, 0.22), ("b", False, 0.26), ("b", False, 0.10)]]
    got = evaluate.report(pairs, {"a"})
    assert 0.24 < got["limit"] <= 0.30 and got["calibration"]["missed"] == got["calibration"]["false_accepts"] == 0
    # The control source is judged with a limit it did not take part in.
    assert got["control"] == {"pairs": 3, "good": 1, "bad": 2, "missed": 1, "false_accepts": 0, "missed_pct": 100.0, "false_accept_pct": 0.0}
    with pytest.raises(ValueError):
        evaluate.report(pairs, {"a", "b"})


def test_labels_of_the_repository_are_consistent() -> None:
    doc = json.loads((Path(__file__).resolve().parents[3] / "tests" / "fixtures" / "footage_pairs.json").read_text("utf8"))
    pairs = evaluate.expand(doc)
    assert len(pairs) == 408 and sum(p["fits"] for p in pairs) == 16
    with pytest.raises(ValueError):
        evaluate.expand({**doc, "pictures": [{"text": "x", "fits": ["nobody"]}]})
