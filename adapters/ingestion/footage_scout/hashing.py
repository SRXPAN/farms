"""Perceptual hashing (dHash + pHash) and black-transition frame filtering for footage shots."""

from __future__ import annotations

from pathlib import Path
from typing import Any

import imagehash
from PIL import Image, ImageStat

_HEX_CHARS = frozenset("0123456789abcdef")


def _normalize_hex(raw: Any) -> str:
    if not isinstance(raw, str):
        return ""
    val = raw.strip().lower()
    if len(val) != 16 or not all(ch in _HEX_CHARS for ch in val):
        return ""
    return val


def compute_hashes(thumb_path: Path) -> tuple[str, str]:
    """Compute 64-bit dHash and pHash as 16-char lowercase hex strings."""
    with Image.open(thumb_path) as img:
        dhash = str(imagehash.dhash(img, hash_size=8)).lower()
        phash = str(imagehash.phash(img, hash_size=8)).lower()
    return dhash, phash


def hamming_hex(a: str, b: str) -> int:
    """Return 64-bit Hamming distance between two 16-char hex hashes, or 64 if invalid/empty."""
    na = _normalize_hex(a)
    nb = _normalize_hex(b)
    if not na or not nb:
        return 64
    return (int(na, 16) ^ int(nb, 16)).bit_count()


def is_duplicate_hash(
    dhash: str,
    phash: str,
    existing: list[dict[str, Any]],
    max_dist: int = 6,
) -> bool:
    """True when dhash or phash is within max_dist bits of any existing hash record."""
    if max_dist < 0:
        return False
    nd = _normalize_hex(dhash)
    np = _normalize_hex(phash)
    if not nd and not np:
        return False
    for item in existing:
        if not isinstance(item, dict):
            continue
        if nd and hamming_hex(nd, str(item.get("dhash") or "")) <= max_dist:
            return True
        if np and hamming_hex(np, str(item.get("phash") or "")) <= max_dist:
            return True
    return False


def is_black_transition(samples: tuple[Path, Path, Path], min_luma: float = 14.0) -> bool:
    """True if first, middle, or last sample frame has mean grayscale luminance below min_luma."""
    for sample_path in samples:
        with Image.open(sample_path) as img:
            mean_luma = float(ImageStat.Stat(img.convert("L")).mean[0])
        if mean_luma < min_luma:
            return True
    return False
