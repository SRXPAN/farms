from __future__ import annotations

from typing import Any

HOOK_DURATION_MS = 3500


def _fmt_ass_time(ms: int) -> str:
    ms = max(0, ms)
    cs = (ms // 10) % 100
    total_sec = ms // 1000
    sec = total_sec % 60
    minutes = (total_sec // 60) % 60
    hours = total_sec // 3600
    return f"{hours}:{minutes:02d}:{sec:02d}.{cs:02d}"


def _escape_ass_text(text: str) -> str:
    return text.replace("\\", "/").replace("{", "(").replace("}", ")").replace("\n", " ").strip()


def _extract_words(transcript: dict[str, Any], offset_ms: int, limit_ms: int) -> list[tuple[int, int, str]]:
    words: list[tuple[int, int, str]] = []
    for seg in transcript.get("segments") or []:
        if not isinstance(seg, dict):
            continue
        seg_words = seg.get("words") or []
        if seg_words:
            for w in seg_words:
                txt = _escape_ass_text(str(w.get("word") or ""))
                if not txt:
                    continue
                ws = int(w.get("start_ms", 0)) - offset_ms
                we = int(w.get("end_ms", 0)) - offset_ms
                if we <= 0 or ws >= limit_ms:
                    continue
                ws = max(0, ws)
                we = min(limit_ms, max(ws + 80, we))
                words.append((ws, we, txt))
            continue

        seg_text = _escape_ass_text(str(seg.get("text") or ""))
        tokens = [t for t in seg_text.split() if t]
        if not tokens:
            continue
        ss = int(seg.get("start_ms", 0)) - offset_ms
        se = int(seg.get("end_ms", 0)) - offset_ms
        if se <= 0 or ss >= limit_ms:
            continue
        ss = max(0, ss)
        se = min(limit_ms, max(ss + 150, se))
        step = max(80, (se - ss) // len(tokens))
        for i, tok in enumerate(tokens):
            ws = ss + i * step
            we = min(se, ws + step) if i < len(tokens) - 1 else se
            if we > ws:
                words.append((ws, we, tok))
    return words


def _caption_chunks(words: list[tuple[int, int, str]], breaks: set[int]):
    """Keep sentence and scene boundaries, avoiding a final one-word flash."""
    start = 0
    for stop, (_, end_ms, text) in enumerate(words, 1):
        terminal = text.rstrip('"”’»)').endswith((".", "!", "?", "…"))
        if stop < len(words) and not terminal:
            next_ms = words[stop][0]
            if next_ms not in breaks and next_ms - end_ms < 500:
                continue
        while start < stop:
            # A five-word tail reads better as 3+2 than 4+1.
            size = 3 if stop - start == 5 else 4
            cut = min(stop, start + size)
            yield words[start:cut]
            start = cut


def build_ass(
    transcript: dict[str, Any],
    clip_offset_ms: int,
    clip_duration_sec: float,
    hook_text: str = "",
    font_family: str = "Montserrat",
) -> str:
    limit_ms = max(1000, round(clip_duration_sec * 1000))
    header = "\n".join([
        "[Script Info]",
        "ScriptType: v4.00+",
        "PlayResX: 1080",
        "PlayResY: 1920",
        "WrapStyle: 0",
        "ScaledBorderAndShadow: yes",
        "",
        "[V4+ Styles]",
        (
            "Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, "
            "Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, "
            "Alignment, MarginL, MarginR, MarginV, Encoding"
        ),
        (
            f"Style: Default,{font_family},68,&H0000FFFF,&H00FFFFFF,&H00000000,&H80000000,"
            "-1,0,0,0,100,100,0,0,1,4,2,2,120,170,500,1"
        ),
        (
            f"Style: Hook,{font_family},60,&H00FFFFFF,&H00FFFFFF,&H00000000,&H80000000,"
            "-1,0,0,0,100,100,0,0,1,5,2,8,120,170,300,1"
        ),
        "",
        "[Events]",
        "Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text",
    ])

    events: list[str] = []
    clean_hook = _escape_ass_text(hook_text)
    if clean_hook:
        hook_end = min(limit_ms, HOOK_DURATION_MS)
        events.append(f"Dialogue: 1,{_fmt_ass_time(0)},{_fmt_ass_time(hook_end)},Hook,,0,0,0,,{clean_hook}")

    words = _extract_words(transcript, clip_offset_ms, limit_ms)
    breaks = {
        int(w["start_ms"]) - clip_offset_ms
        for seg in transcript.get("segments") or [] if isinstance(seg, dict)
        for w in seg.get("words") or [] if w.get("break_before")
    }
    for chunk in _caption_chunks(words, breaks):
        start_ms = chunk[0][0]
        end_ms = max(start_ms + 150, chunk[-1][1])
        parts = []
        for i, (ws, we, tok) in enumerate(chunk):
            # ASS karaoke durations accumulate. Include short inter-word
            # gaps and quantize absolute boundaries exactly as _fmt_ass_time.
            until = chunk[i + 1][0] if i + 1 < len(chunk) else we
            cs = max(1, until // 10 - ws // 10)
            parts.append(f"{{\\kf{cs}}}{tok}")
        line_text = " ".join(parts)
        events.append(f"Dialogue: 0,{_fmt_ass_time(start_ms)},{_fmt_ass_time(end_ms)},Default,,0,0,0,,{line_text}")

    return header + "\n" + "\n".join(events) + "\n"
