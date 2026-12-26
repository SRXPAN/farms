"""How well each picture shows each English description: CLIP ViT-B/32 on the CPU, no network."""

from __future__ import annotations

from pathlib import Path
from typing import Any

import numpy as np

MODEL_ID = "Qdrant/clip-ViT-B-32"
# CLIP reads words, so a "ROCKSTAR GAMES PRESENTS" card wins any sentence with that name. Cards are told
# apart by what they look like: on real shots they lead by 0.05-0.06, ordinary frames by 0.036 at most.
CARDS = ["a title card with large text on a plain background", "a company logo on a plain background"]
SCENES = ["a movie scene", "a photo of a place, a person or a car"]
CARD_LEAD = 0.045


def unit(rows: Any) -> np.ndarray:
    m = np.asarray(list(rows), dtype=np.float32)
    return m / np.maximum(np.linalg.norm(m, axis=1, keepdims=True), 1e-9)


def load(models: Path) -> tuple[Any, Any]:
    for part in ("text", "vision"):
        if not (models / part / "model.onnx").is_file():
            raise FileNotFoundError(f"clip/{part}")
    from fastembed import ImageEmbedding, TextEmbedding

    cpu = ["CPUExecutionProvider"]
    return (TextEmbedding(f"{MODEL_ID}-text", specific_model_path=str(models / "text"), providers=cpu),
            ImageEmbedding(f"{MODEL_ID}-vision", specific_model_path=str(models / "vision"), providers=cpu))


def scores(texts: list[str], images: list[str], models: Path, loader: Any = load) -> list[list[float]]:
    """One row per text, one cosine similarity per image. Title cards get zero."""
    text_model, image_model = loader(models)
    table = unit(text_model.embed([*texts, *CARDS, *SCENES])) @ unit(image_model.embed(images)).T
    if table.shape != (len(texts) + 4, len(images)) or not np.isfinite(table).all():
        raise ValueError("неочікувана відповідь моделі")
    look = table[len(texts):]
    table = np.where(look[:2].max(axis=0) - look[2:].max(axis=0) > CARD_LEAD, 0, table[: len(texts)])
    return [[round(float(x), 4) for x in row] for row in table]
