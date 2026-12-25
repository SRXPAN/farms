"""SRT/VTT editor subtitle export from ASS using pysubs2."""

from __future__ import annotations

import os
import re
from pathlib import Path

import pysubs2

_ASS_TAG_RE = re.compile(r"\{[^}]*\}")


def _clean_line(text: str) -> str:
    stripped = _ASS_TAG_RE.sub("", text).replace(r"\N", " ").replace(r"\n", " ").replace(r"\h", " ")
    return " ".join(stripped.split())


def _write_atomic(target: Path, content: str) -> Path:
    part = target.with_name(f"{target.name}.part")
    try:
        part.write_text(content, encoding="utf-8")
        with part.open("r+b") as fh:
            fh.flush()
            os.fsync(fh.fileno())
        os.replace(part, target)
    except Exception:
        part.unlink(missing_ok=True)
        raise
    return target


def export_editor_subs(ass_path: Path, out_dir: Path | None = None) -> dict[str, str]:
    """Export spoken `Default` dialogue lines from `subs.ass` to atomic `subs.srt` and `subs.vtt`."""
    ass_file = Path(ass_path)
    target_dir = Path(out_dir) if out_dir is not None else ass_file.parent
    target_dir.mkdir(parents=True, exist_ok=True)

    subs = pysubs2.load(str(ass_file), encoding="utf-8", format_="ass")
    cues: list[pysubs2.SSAEvent] = []
    for event in subs.events:
        if event.is_comment or event.style != "Default":
            continue
        start = max(0, int(event.start))
        end = int(event.end)
        text = _clean_line(event.text)
        if end <= start or not text:
            continue
        cues.append(pysubs2.SSAEvent(start=start, end=end, text=text, style="Default"))

    cues.sort(key=lambda ev: (ev.start, ev.end))
    normalized: list[pysubs2.SSAEvent] = []
    for ev in cues:
        if normalized and ev.start < normalized[-1].end:
            normalized[-1].end = ev.start
            if normalized[-1].end <= normalized[-1].start:
                normalized.pop()
        normalized.append(ev)

    clean = pysubs2.SSAFile()
    clean.events = normalized
    srt_text = clean.to_string("srt") if normalized else ""
    vtt_text = clean.to_string("vtt") if normalized else ""

    srt_path = _write_atomic(target_dir / "subs.srt", srt_text)
    vtt_path = _write_atomic(target_dir / "subs.vtt", vtt_text)
    return {"srt": str(srt_path), "vtt": str(vtt_path)}
