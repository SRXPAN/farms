"""CPU-only background-removed PNG overlay preparation and cover sticker compositing."""

from __future__ import annotations

import hashlib
import os
from collections.abc import Callable
from pathlib import Path
from typing import Any


def _atomic_finalize(part_path: Path, final_path: Path) -> Path:
    if not part_path.exists() or part_path.stat().st_size == 0:
        raise FileNotFoundError(f"порожній або відсутній файл: {part_path}")
    with part_path.open("r+b") as fh:
        fh.flush()
        os.fsync(fh.fileno())
    os.replace(part_path, final_path)
    return final_path


def _sha256_file(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as fh:
        while chunk := fh.read(1048576):
            digest.update(chunk)
    return digest.hexdigest()


def prepare_overlay(
    staged_img: Path | None,
    project_root: Path,
    *,
    session_factory: Callable[[], Any] | None = None,
) -> Path | None:
    """Segment staged_img to a transparent RGBA PNG cached by SHA-256 (CPU u2netp only)."""
    if staged_img is None:
        return None
    src = Path(staged_img)
    if not src.is_file() or src.stat().st_size <= 0:
        return None

    root = Path(project_root).resolve()
    u2net_dir = (root / "tools" / "models" / "u2net").resolve()
    os.environ["U2NET_HOME"] = str(u2net_dir)

    cache_dir = root / "data" / "cache" / "overlays"
    cache_path = cache_dir / f"{_sha256_file(src)}.png"
    if cache_path.is_file() and cache_path.stat().st_size > 0:
        return cache_path

    if session_factory is None and not (u2net_dir / "u2netp.onnx").is_file():
        return None

    part = cache_dir / f"{cache_path.stem}.{os.getpid()}.part.png"
    try:
        import rembg

        cache_dir.mkdir(parents=True, exist_ok=True)
        raw = src.read_bytes()
        session = (
            session_factory()
            if session_factory is not None
            else rembg.new_session("u2netp", providers=["CPUExecutionProvider"])
        )
        cutout = rembg.remove(raw, session=session)
        if isinstance(cutout, (bytes, bytearray)):
            part.write_bytes(cutout)
        elif hasattr(cutout, "save"):
            cutout.save(part, format="PNG")
        else:
            return None
        return _atomic_finalize(part, cache_path)
    except (ImportError, OSError, ValueError, RuntimeError):  # rembg is not a part of an installed copy
        return None
    finally:
        part.unlink(missing_ok=True)


def apply_cover_sticker(cover_jpg: Path, sticker_png: Path | None) -> bool:
    """Composite transparent sticker_png onto cover_jpg (bottom-right above safe band)."""
    if cover_jpg is None or sticker_png is None:
        return False
    cover_path, sticker_path = Path(cover_jpg), Path(sticker_png)
    if not cover_path.is_file() or not sticker_path.is_file():
        return False

    part = cover_path.with_name(f"{cover_path.stem}.{os.getpid()}.part{cover_path.suffix}")
    try:
        from PIL import Image

        with Image.open(cover_path) as cov_raw, Image.open(sticker_path) as stk_raw:
            base = cov_raw.convert("RGBA")
            sticker = stk_raw.convert("RGBA")
        cw, ch = base.size
        if cw <= 0 or ch <= 0 or sticker.width <= 0 or sticker.height <= 0:
            return False

        max_w = max(1, int(cw * 0.24))
        max_h = max(1, int(ch * 0.24))
        sticker.thumbnail((max_w, max_h), Image.Resampling.LANCZOS)

        margin_x = max(24, int(cw * 0.11))
        margin_y = max(48, int(ch * 0.28))
        dest_x = max(0, cw - sticker.width - margin_x)
        dest_y = max(0, ch - sticker.height - margin_y)
        base.alpha_composite(sticker, dest=(dest_x, dest_y))
        base.convert("RGB").save(part, format="JPEG", quality=92)
        _atomic_finalize(part, cover_path)
        return True
    except (OSError, ValueError, RuntimeError):
        return False
    finally:
        part.unlink(missing_ok=True)
