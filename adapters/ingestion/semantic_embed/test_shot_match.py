from __future__ import annotations

from pathlib import Path

import numpy as np
import pytest

import main as embed_main
import shot_match


class Fake:
    def __init__(self, rows: list[list[float]]) -> None:
        self.rows = rows

    def embed(self, _items: list[str]) -> list[np.ndarray]:
        return [np.array(r) for r in self.rows]


def req(tmp_path: Path, **payload: object) -> embed_main.AdapterRequest:
    return embed_main.AdapterRequest(job_id="m1", schema_version="1.1", workdir=str(tmp_path), payload=payload)


def test_scores_are_cosine_per_text_and_image() -> None:
    texts = [[2, 0, 0], [0, 5, 0], [0, 0, 1], [0, 0, 1], [1, 1, 0], [1, 1, 0]]  # two scenes, two cards, two pictures
    got = shot_match.scores(["a", "b"], ["1", "2", "torn", "3", "card"], Path(),
                            loader=lambda _: (Fake(texts), Fake([[1, 0, 0], [0, 1, 0], [3, 3, 0], [1, 0, 3]])),
                            check=lambda path: path != "torn")
    # One torn still has no score, the other pictures keep theirs.
    assert got == [[1.0, 0.0, None, 0.7071, 0.0], [0.0, 1.0, None, 0.7071, 0.0]]


def test_missing_weights_are_skipped_not_failed(tmp_path: Path) -> None:
    res = embed_main.process_request(req(tmp_path, texts=["a cat"], images=["x.jpg"], models_dir=str(tmp_path)))
    assert res.ok and res.data is not None and res.data["skipped"] is True


def test_bad_images_are_rejected(tmp_path: Path) -> None:
    assert not embed_main.process_request(req(tmp_path, texts=["a cat"], images=[])).ok


def test_real_model_tells_colours_apart(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    models = Path(__file__).resolve().parents[3] / "tools" / "models" / "clip"
    if not (models / "vision" / "model.onnx").is_file():
        pytest.skip("scripts/ensure_clip.py has not been run")
    from PIL import Image

    monkeypatch.setattr(shot_match, "CARD_LEAD", 9)  # a plain colour does look like a card
    paths = []
    for name, colour in (("red", (220, 20, 20)), ("green", (20, 180, 40))):
        paths.append(str(tmp_path / f"{name}.png"))
        Image.new("RGB", (224, 224), colour).save(paths[-1])
    res = embed_main.process_request(req(tmp_path, texts=["a solid red picture", "a solid green picture"],
                                         images=paths, models_dir=str(models)))
    assert res.data is not None and not res.data["skipped"], res
    s = res.data["scores"]
    assert s[0][0] > s[0][1] and s[1][1] > s[1][0]
