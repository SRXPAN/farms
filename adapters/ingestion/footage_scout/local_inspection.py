"""Local-only inspection. No searches, network downloads or Vision requests."""

from __future__ import annotations

import math
import subprocess
from pathlib import Path
from typing import Any

import composition
import hashing
import shots
import text_hints
from protocol import AdapterRequest, AdapterResult, atomic_finalize


def owned(root: Path, raw: str, suffix: str) -> Path:
    base = root / "data" / "assets" / "topics"
    path = Path(raw)
    if not path.is_absolute():
        path = root / path
    rel = path.resolve(strict=True).relative_to(base)
    if (path.is_symlink() or not path.is_file() or path.suffix.lower() != suffix
            or len(rel.parts) not in (3, 4) or rel.parts[1] != "shots"
            or (len(rel.parts) == 4 and rel.parts[2] != "thumbs")):
        raise ValueError("unexpected shot path")
    return path


def upload(root: Path, payload: dict[str, Any]) -> dict[str, Any]:
    mp4 = owned(root, payload["upload"], ".mp4")
    if not mp4.name.startswith("up_"):
        raise ValueError("invalid upload")
    opts = ["-protocol_whitelist", "file", "-f", "mov"]
    info = subprocess.run(
        ["ffprobe", "-v", "error", *opts, "-select_streams", "v:0", "-show_entries", "stream=duration",
         "-of", "csv=p=0", str(mp4)], capture_output=True, text=True, timeout=12, check=True,
    )
    seconds = float(info.stdout.strip().split(",")[0])
    if not math.isfinite(seconds) or seconds <= 0:
        raise ValueError("invalid duration")
    thumb = mp4.with_suffix(".jpg")
    for frac, path in zip((0.08, 0.50, 0.92), shots.samples(thumb), strict=True):
        if path.exists() or path.is_symlink():
            raise ValueError("thumbnail already exists")
        part = path.with_suffix(".part.jpg")
        try:
            proc = shots.ffmpeg(["-nostdin", "-ss", str(frac * seconds), *opts, "-i", str(mp4),
                                 "-map", "0:v:0", "-vf", "scale=384:-2", "-frames:v", "1", "-q:v", "3", str(part)])
            if proc.returncode != 0 or not part.is_file() or not part.stat().st_size:
                raise ValueError("unreadable video")
            atomic_finalize(part, path)
        finally:
            part.unlink(missing_ok=True)
    if payload.get("filter_black", True) and hashing.is_black_transition(shots.samples(thumb)):
        raise ValueError("black frame")
    dhash, phash = hashing.compute_hashes(thumb)
    return {"thumb_path": str(thumb), "duration_ms": round(seconds * 1000), "dhash": dhash, "phash": phash}


def inspect_local(req: AdapterRequest) -> AdapterResult:
    if req.dry_run:
        return AdapterResult(ok=True, data={"dry_run": True})
    p = req.payload
    try:
        root = Path(p["project_root"]).resolve(strict=True)
        if p["action"] == "inspect_upload":
            row = upload(root, p)
            text_hints.analyze(root, [row])
            return AdapterResult(ok=True, data=row)
        if p["action"] == "inspect_composition":
            try:
                return AdapterResult(ok=True, data={"composition": composition.inspect(root, p, Path(req.workdir))})
            except Exception:  # noqa: BLE001 - OpenCV raises its own kinds, and this is only a hint
                return AdapterResult(ok=True, data={"skipped": True})
        files = p["files"]
        if not isinstance(files, dict) or not 1 <= len(files) <= 160:
            raise ValueError("invalid batch")
        rows = []
        for key, raw in files.items():
            try:
                rows.append({"id": key, "thumb_path": str(owned(root, raw, ".jpg"))})
            except (OSError, ValueError):
                continue
        warning = text_hints.analyze(root, rows)
        hints = {row["id"]: row["text_hint"] for row in rows if "text_hint" in row}
        return AdapterResult(ok=True, data={"hints": hints, "text_warning": warning})
    except (OSError, ValueError, KeyError, TypeError, subprocess.SubprocessError):
        return AdapterResult(ok=False, error_code="INVALID_MEDIA", error_reason="Не вдалося перевірити медіа")
