from __future__ import annotations

from typing import Any


def compute_render_window(payload: dict[str, Any], probed_dur: float) -> tuple[list[str], int, float]:
    """Map source-timeline clip bounds onto the renderer's input file.

    Returns ``(ffmpeg trim args, subtitle offset in source ms, clip duration in seconds)``.

    The input file starts at ``input_offset_ms`` on the source timeline: 0 for the full donor and
    ``max(0, start_ms - pad_ms)`` for a yt-dlp cut section. The trim seeks to
    ``start_ms - input_offset_ms`` and lasts exactly ``end_ms - start_ms``, and subtitles are
    shifted by ``start_ms``, so output t=0 is exactly the clip start and speech stays in sync.
    """
    if "start_ms" in payload and "end_ms" in payload:
        start_ms = int(payload["start_ms"])
        end_ms = int(payload["end_ms"])
        input_offset_ms = int(payload.get("input_offset_ms") or 0)
        if end_ms > start_ms:
            seek_sec = max(0, start_ms - input_offset_ms) / 1000.0
            dur_sec = (end_ms - start_ms) / 1000.0
            return ["-ss", f"{seek_sec:.3f}", "-t", f"{dur_sec:.3f}"], start_ms, dur_sec

    offset_ms = int(payload.get("clip_offset_ms") or 0)
    dur_sec = float(payload.get("duration_sec") or probed_dur or 30.0)
    return [], offset_ms, dur_sec
